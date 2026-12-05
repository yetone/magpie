package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func balanceRateLimitSandbox(t *testing.T) {
	t.Helper()
	probeSandbox(t)
	old := balanceReadLimits
	balanceReadLimits = newBalanceReadLimits()
	t.Cleanup(func() { balanceReadLimits = old })
}

func saveBalanceRateTestProvider(t *testing.T, p Provider) {
	t.Helper()
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
}

func TestBalanceReadLimitsTakeCanceledContextDoesNotReserveOrigin(t *testing.T) {
	limits := newBalanceReadLimits()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	const endpoint = "https://relay.example/api/usage/token"

	if err := limits.take(ctx, endpoint); err != context.Canceled {
		t.Fatalf("take with canceled context = %v, want context.Canceled", err)
	}
	if state := limits.origins[balanceReadOrigin(endpoint)]; state != nil && !state.lastStart.IsZero() {
		t.Fatalf("canceled read reserved the origin until %s", state.lastStart)
	}
}

func TestBalanceReadLimitsTakeCanceledWhileWaitingReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := newBalanceReadLimits()
		const endpoint = "https://relay.example/api/usage/token"
		if err := limits.take(context.Background(), endpoint); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- limits.take(ctx, endpoint) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if err := <-done; err != context.Canceled {
			t.Fatalf("take canceled while waiting = %v, want context.Canceled", err)
		}
	})
}

func TestKeyBalancesBackOffAfter429(t *testing.T) {
	for _, tc := range []struct {
		name      string
		header    func(time.Time) string
		waitAfter time.Duration
	}{
		{"seconds", func(time.Time) string { return "30" }, 31 * time.Second},
		{"http date", func(now time.Time) string { return now.Add(45 * time.Second).UTC().Format(http.TimeFormat) }, 46 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			balanceRateLimitSandbox(t)
			var clockOffset atomic.Int64
			balanceReadLimits.now = func() time.Time {
				return time.Now().Add(time.Duration(clockOffset.Load()))
			}

			retryAfter := tc.header(balanceReadLimits.now())
			var requests atomic.Int32
			var limited atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				if limited.Load() {
					w.Header().Set("Retry-After", retryAfter)
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte("TooMany Requests"))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, `{"data":{"total_available":1000000}}`)
			}))
			defer srv.Close()

			p := Provider{
				ID:          "balance-rate-test",
				Name:        "Balance rate test",
				Chat:        srv.URL + "/v1",
				Key:         "sk-main",
				KeyName:     "main",
				BalanceURL:  srv.URL + "/api/usage/token",
				BalancePath: "$data.total_available / 500000",
				Keys: []KeyAccount{
					{Name: "second", Key: "sk-second"},
					{Name: "third", Key: "sk-third"},
					{Name: "fourth", Key: "sk-fourth"},
				},
			}
			saveBalanceRateTestProvider(t, p)

			initial := KeyBalances(context.Background())
			if got, want := requests.Load(), int32(4); got != want {
				t.Fatalf("initial refresh sent %d requests, want %d", got, want)
			}
			for _, q := range initial {
				if q.Balance != "$2.00" {
					t.Fatalf("initial balance for %q = %q, want $2.00", q.User, q.Balance)
				}
			}

			// Reads to one origin start balanceReadStagger apart, so a read
			// that left before the first 429 came back reaches the server
			// too: on a busy machine that answer can take longer than the
			// stagger (#9010). What is held is every read after it, here
			// and on the next refresh; TestBalanceReadsQueuedBehindA429AreSkipped
			// checks the queued ones on synctest's clock.
			limited.Store(true)
			RefreshUsage(context.Background(), p.ID, "")
			limitedRefresh := requests.Load()
			if limitedRefresh < 5 || limitedRefresh > 8 {
				t.Fatalf("refresh after a 429 sent %d requests in all, want 1 to 4 new ones", limitedRefresh)
			}
			for _, q := range KeyBalances(context.Background()) {
				if q.Balance != "$2.00" || q.ReadError == "" || !strings.Contains(q.ReadError, "429") {
					t.Fatalf("429 discarded last good balance for %q: %+v", q.User, q)
				}
			}

			RefreshUsage(context.Background(), p.ID, "")
			if got := requests.Load(); got != limitedRefresh {
				t.Fatalf("refresh during Retry-After sent %d new requests, want none", got-limitedRefresh)
			}

			clockOffset.Store(int64(tc.waitAfter))
			limited.Store(false)
			RefreshUsage(context.Background(), p.ID, "")
			if got, want := requests.Load(), limitedRefresh+4; got != want {
				t.Fatalf("refresh after Retry-After sent %d new requests, want 4", got-limitedRefresh)
			}
		})
	}
}

// Reads to one origin start balanceReadStagger apart, timed on synctest's
// clock rather than the wall's, so a busy machine can't bring two closer.
func TestBalanceReadsToOneOriginAreStaggered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := newBalanceReadLimits()
		const endpoint = "https://relay.example/api/usage/token"
		var mu sync.Mutex
		var starts []time.Time
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if err := limits.take(context.Background(), endpoint); err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				starts = append(starts, time.Now())
				mu.Unlock()
			})
		}
		// another origin isn't held behind this one's
		other := time.Now()
		if err := limits.take(context.Background(), "https://other.example/api/usage/token"); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(other); waited != 0 {
			t.Fatalf("another origin's read waited %s", waited)
		}
		wg.Wait()
		sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
		for i := 1; i < len(starts); i++ {
			if gap := starts[i].Sub(starts[i-1]); gap < balanceReadStagger {
				t.Fatalf("same-origin reads started %s apart, want at least %s", gap, balanceReadStagger)
			}
		}
	})
}

// A read still waiting for its turn at an origin when another read there is
// answered 429 never goes out: it is skipped with the pause, on synctest's
// clock, however slowly the 429 came back.
func TestBalanceReadsQueuedBehindA429AreSkipped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limits := newBalanceReadLimits()
		const endpoint = "https://relay.example/api/usage/token"
		if err := limits.take(context.Background(), endpoint); err != nil {
			t.Fatal(err)
		}
		results := make(chan error, 3)
		for range 3 {
			go func() { results <- limits.take(context.Background(), endpoint) }()
		}
		synctest.Wait()
		// The first read's 429 comes back before the stagger lets the next go.
		time.Sleep(balanceReadStagger / 2)
		if err := limits.rateLimited(endpoint, "30", []byte("TooMany Requests")); err == nil {
			t.Fatal("429 recorded no pause")
		}
		for range 3 {
			err := <-results
			if err == nil || !strings.Contains(err.Error(), "balance lookup paused") {
				t.Errorf("a read queued behind the 429 = %v, want it skipped with the pause", err)
			}
		}
	})
}

func TestBalance429WithoutRetryAfterBacksOff(t *testing.T) {
	balanceRateLimitSandbox(t)

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("TooMany Requests"))
	}))
	defer srv.Close()

	p := Provider{ID: "balance-backoff-test", Name: "Relay", Key: "sk", BalanceURL: srv.URL + "/api/usage/token", BalancePath: "data.total_available"}
	_, _, err := Balance(context.Background(), p)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "429") {
		t.Fatalf("first read error = %v, want 429", err)
	}
	_, _, err = Balance(context.Background(), p)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "retry") {
		t.Fatalf("read during fallback backoff error = %v, want a retry wait", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("rate-limited endpoint was called %d times before backoff elapsed, want 1", got)
	}
}

func TestBalanceBackoffGrowsAfterRepeated429(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	limits := newBalanceReadLimits()
	limits.now = func() time.Time { return now }
	limits.jitter = func(span time.Duration) time.Duration { return span / 2 }
	const endpoint = "https://relay.example/api/usage/token"
	body := []byte("TooMany Requests")

	firstErr := limits.rateLimited(endpoint, "", body)
	first, ok := firstErr.(*balanceRateLimitError)
	if !ok {
		t.Fatalf("first 429 error = %T, want *balanceRateLimitError", firstErr)
	}
	if got, want := first.until.Sub(now), balanceRetryBase; got != want {
		t.Fatalf("first retry delay = %s, want %s", got, want)
	}
	if err := limits.cooldownError(endpoint); err == nil {
		t.Fatal("a request was allowed before the first backoff expired")
	}

	now = first.until
	secondErr := limits.rateLimited(endpoint, "", body)
	second, ok := secondErr.(*balanceRateLimitError)
	if !ok {
		t.Fatalf("second 429 error = %T, want *balanceRateLimitError", secondErr)
	}
	if got, want := second.until.Sub(now), 2*balanceRetryBase; got != want {
		t.Fatalf("second retry delay = %s, want exponential delay %s", got, want)
	}
}

func TestBalanceLateSuccessDoesNotClearActive429Cooldown(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	limits := newBalanceReadLimits()
	limits.now = func() time.Time { return now }
	const endpoint = "https://relay.example/api/usage/token"
	if err := limits.rateLimited(endpoint, "30", []byte("TooMany Requests")); err == nil {
		t.Fatal("429 did not establish a cooldown")
	}

	// A request that was already in flight can succeed after another read
	// received the 429; that late success must not release queued reads early.
	limits.clear(endpoint)
	if err := limits.cooldownError(endpoint); err == nil {
		t.Fatal("late success cleared the active Retry-After cooldown")
	}
}

func TestBalanceCredit429DoesNotBecomeRateLimitBackoff(t *testing.T) {
	balanceRateLimitSandbox(t)

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":1113,"message":"余额不足"}`))
			return
		}
		_, _ = fmt.Fprint(w, `{"data":{"total_available":500000}}`)
	}))
	defer srv.Close()

	p := Provider{ID: "balance-credit-test", Name: "Relay", Key: "sk", BalanceURL: srv.URL + "/api/usage/token", BalancePath: "data.total_available"}
	if _, _, err := Balance(context.Background(), p); err == nil {
		t.Fatal("first read succeeded despite the balance refusal")
	}
	if got, ok, err := Balance(context.Background(), p); err != nil || !ok || got != "500000.00" {
		t.Fatalf("second read = %q %v %v, want successful balance read", got, ok, err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("balance refusal blocked the second request: got %d requests, want 2", got)
	}
}

func TestBalanceProbe429IsNotRememberedAsNoBalance(t *testing.T) {
	balanceRateLimitSandbox(t)

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/v1/usage" {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("TooMany Requests"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := Provider{ID: "balance-probe-rate-test", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk"}
	if _, ok, err := Balance(context.Background(), p); err == nil || !ok || !strings.Contains(err.Error(), "429") {
		t.Fatalf("probe result = %v, %v; want a reported 429", ok, err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("probe sent %d requests after a 429, want it to stop at 1", got)
	}
}
