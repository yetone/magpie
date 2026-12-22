package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// balancePaceServer answers a balance of $2.00 until limited is set, then
// a rate-limit 429 that asks for 30s; requests counts what reached it.
func balancePaceServer(t *testing.T) (srv *httptest.Server, requests *atomic.Int32, limited *atomic.Bool) {
	t.Helper()
	requests, limited = new(atomic.Int32), new(atomic.Bool)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if limited.Load() {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("Too Many Requests"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":{"total_available":1000000}}`)
	}))
	t.Cleanup(srv.Close)
	return srv, requests, limited
}

// balancePaceClock moves balanceReadLimits' clock; KeyBalances' own
// minute cache goes by the wall's, so each read is a fresh one.
func balancePaceClock(t *testing.T) func(time.Duration) {
	t.Helper()
	var offset atomic.Int64
	balanceReadLimits.now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
	return func(d time.Duration) {
		offset.Add(int64(d))
		keyBalanceCache.Lock()
		keyBalanceCache.at = time.Time{}
		keyBalanceCache.Unlock()
	}
}

func balancePaceProvider(url string, every int) Provider {
	return Provider{
		ID: "balance-pace-test", Name: "Balance pace test", Chat: url + "/v1",
		Key: "sk-main", KeyName: "main",
		BalanceURL: url + "/api/usage/token", BalancePath: "$data.total_available / 500000",
		BalanceEvery: every,
		Keys:         []KeyAccount{{Name: "second", Key: "sk-second"}},
	}
}

// cxzlw on Discord: a relay that limits its balance query answered 429,
// and once the pause was over magpie asked every minute again, so the
// relay's own dashboard was refused too. After a rate-limit 429 an
// endpoint is read at most every balanceSlowEvery, for a day; the card
// keeps its last reading, said to be not refreshed this time.
func TestBalanceReadsStaySlowAfterA429(t *testing.T) {
	balanceRateLimitSandbox(t)
	advance := balancePaceClock(t)
	srv, requests, limited := balancePaceServer(t)
	saveBalanceRateTestProvider(t, balancePaceProvider(srv.URL, 0))

	KeyBalances(context.Background())
	if got := requests.Load(); got != 2 {
		t.Fatalf("first read sent %d requests, want 2", got)
	}
	advance(time.Minute)
	KeyBalances(context.Background())
	if got := requests.Load(); got != 4 {
		t.Fatalf("a minute on, magpie's own pace sent %d requests in all, want 4", got)
	}

	limited.Store(true)
	advance(time.Minute)
	KeyBalances(context.Background())
	after429 := requests.Load()
	if after429 < 5 || after429 > 6 {
		t.Fatalf("the 429 read sent %d requests in all, want 5 or 6", after429)
	}
	limited.Store(false)

	// the pause (30s) is long over, the slow pace is not
	for _, d := range []time.Duration{time.Minute, 3 * time.Minute, 4 * time.Minute} {
		advance(d)
		qs := KeyBalances(context.Background())
		if got := requests.Load(); got != after429 {
			t.Fatalf("%s after the 429 magpie asked again (%d new requests)", d, got-after429)
		}
		for _, q := range qs {
			if q.Balance != "$2.00" {
				t.Fatalf("a read not due lost %q's last balance: %+v", q.User, q)
			}
		}
	}
	for _, q := range KeyBalances(context.Background()) {
		if !q.ReadDeferred || q.ReadError != "" {
			t.Fatalf("%q's card isn't said to be not refreshed this time: deferred %v, error %q", q.User, q.ReadDeferred, q.ReadError)
		}
	}

	advance(3 * time.Minute) // 11 minutes after the 429
	KeyBalances(context.Background())
	if got := requests.Load(); got != after429+2 {
		t.Fatalf("10 minutes after the 429 sent %d new requests, want 2", got-after429)
	}

	// a day without another 429: magpie's own pace again
	advance(balanceSlowFor)
	KeyBalances(context.Background())
	n := requests.Load()
	advance(time.Minute)
	KeyBalances(context.Background())
	if got := requests.Load(); got != n+2 {
		t.Fatalf("a day after the 429, a minute on sent %d new requests, want 2", got-n)
	}
}

// The provider's own interval (BalanceEvery) paces every key's reads,
// and the user asking a card again reads it at once.
func TestBalanceEveryPacesReadsButNotARefresh(t *testing.T) {
	balanceRateLimitSandbox(t)
	advance := balancePaceClock(t)
	srv, requests, _ := balancePaceServer(t)
	p := balancePaceProvider(srv.URL, 30)
	saveBalanceRateTestProvider(t, p)

	KeyBalances(context.Background())
	if got := requests.Load(); got != 2 {
		t.Fatalf("first read sent %d requests, want 2", got)
	}
	advance(29 * time.Minute)
	KeyBalances(context.Background())
	if got := requests.Load(); got != 2 {
		t.Fatalf("29 minutes on, an interval of 30 sent %d new requests", got-2)
	}
	RefreshUsage(context.Background(), p.ID, "")
	if got := requests.Load(); got != 4 {
		t.Fatalf("a card asked again sent %d new requests, want 2", got-2)
	}
	advance(2 * time.Minute)
	KeyBalances(context.Background())
	if got := requests.Load(); got != 4 {
		t.Fatalf("2 minutes on, not 30 past the last read, sent %d new requests", got-4)
	}
	advance(29 * time.Minute)
	KeyBalances(context.Background())
	if got := requests.Load(); got != 6 {
		t.Fatalf("31 minutes on sent %d new requests, want 2", got-4)
	}
}

// An interval is kept between 0 and a day, and a save that names none
// keeps the one set.
func TestBalanceEveryBounds(t *testing.T) {
	for _, tc := range []struct{ in, want int }{{-5, 0}, {0, 0}, {15, 15}, {MaxBalanceEvery + 1, MaxBalanceEvery}} {
		if got := normalize(Provider{ID: "x", BalanceEvery: tc.in}).BalanceEvery; got != tc.want {
			t.Errorf("BalanceEvery %d normalized to %d, want %d", tc.in, got, tc.want)
		}
	}
}
