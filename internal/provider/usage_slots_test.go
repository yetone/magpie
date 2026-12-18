package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
)

// zaizai on Discord (12-18): with 400+ ChatGPT accounts, a refresh of
// Usage read every one of them at once, and many said "Couldn't reach
// ChatGPT — check the network or the proxy" while others on the same
// proxy read. Each vendor host now has usageReadsAtOnce reads in flight
// at most, and a read waiting its turn doesn't use up the refresh's time.

// usageInFlight is ChatGPT's /wham/usage on loopback, counting the reads
// in flight together: each is one connection (HTTP/1.1, codexBackend).
type usageInFlight struct {
	mu   sync.Mutex
	now  int
	most int
	reqs int
}

func (f *usageInFlight) counts() (most, reqs int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.most, f.reqs
}

// chatgptInFlightFake serves /wham/usage, each answer held by hold while
// counted in flight.
func chatgptInFlightFake(t *testing.T, hold func(f *usageInFlight)) *usageInFlight {
	t.Helper()
	f := &usageInFlight{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/wham/usage" {
			w.WriteHeader(404)
			return
		}
		f.mu.Lock()
		f.now++
		f.reqs++
		f.most = max(f.most, f.now)
		f.mu.Unlock()
		hold(f)
		f.mu.Lock()
		f.now--
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window": map[string]any{"used_percent": 12, "limit_window_seconds": 18000}}})
	}))
	t.Cleanup(srv.Close)
	old := CodexBase
	CodexBase = srv.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	// as magpie sends them: through netproxy's transports
	oldT := http.DefaultClient.Transport
	http.DefaultClient.Transport = netproxy.Dispatch(http.DefaultTransport.(*http.Transport).Clone())
	t.Cleanup(func() { http.DefaultClient.Transport = oldT })
	return f
}

// codexAccounts signs Codex in (me@example.com) and saves n more ChatGPT
// accounts beside it, as magpie keeps them. users are every account's.
func codexAccounts(t *testing.T, n int) (users []string) {
	t.Helper()
	signIn(t)
	exp := float64(time.Now().Add(time.Hour).Unix())
	var ls []savedLogin
	for i := range n {
		u := fmt.Sprintf("plus%03d@example.com", i)
		auth, err := json.Marshal(map[string]any{
			"auth_mode": "chatgpt",
			"tokens": map[string]any{
				"id_token":      fakeJWT(map[string]any{"email": u, "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus"}}),
				"access_token":  fakeJWT(map[string]any{"exp": exp}),
				"refresh_token": "r-" + u, "account_id": "acct-" + u,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		ls = append(ls, savedLogin{Agent: "codex", User: u, Plan: "plus", Seen: time.Now(), Auth: auth})
		users = append(users, u)
	}
	saveLogins(t, ls...)
	rememberLogins(true)
	users = append(users, "me@example.com")
	if got := len(Logins("codex")); got != len(users) {
		t.Fatalf("%d Codex accounts, want %d", got, len(users))
	}
	return users
}

func forgetUsageReadings() {
	loginUsageCache.Lock()
	loginUsageCache.m = nil
	loginUsageCache.Unlock()
}

// unread lists users whose reading in u isn't the fake's.
func unread(users []string, u map[string]SubscriptionQuota) (failed []string) {
	for _, user := range users {
		q := u[user]
		if q.Error != "" || q.ReadError != "" || len(q.Windows) != 1 || q.Windows[0].Used != 12 {
			failed = append(failed, fmt.Sprintf("%s: error %q read error %q windows %+v", user, q.Error, q.ReadError, q.Windows))
		}
	}
	return failed
}

func shortList(s []string) string {
	if len(s) > 5 {
		return strings.Join(s[:5], "\n") + fmt.Sprintf("\n… and %d more", len(s)-5)
	}
	return strings.Join(s, "\n")
}

// The reporter's case: 400 ChatGPT accounts read together have
// usageReadsAtOnce of them in flight at most, and every one is read.
func TestUsageReadsAtOnceForManyAccounts(t *testing.T) {
	users := codexAccounts(t, 400)
	// each answer takes 50ms, as a vendor's does: reads at once overlap
	f := chatgptInFlightFake(t, func(*usageInFlight) { time.Sleep(50 * time.Millisecond) })
	forgetUsageReadings()
	u := LoginUsage(context.Background(), "codex")
	if failed := unread(users, u); len(failed) > 0 {
		t.Errorf("%d of %d accounts not read:\n%s", len(failed), len(users), shortList(failed))
	}
	most, reqs := f.counts()
	if most > usageReadsAtOnce {
		t.Errorf("%d reads in flight to chatgpt.com at once, want %d at most", most, usageReadsAtOnce)
	}
	if reqs < len(users) {
		t.Errorf("%d reads for %d accounts", reqs, len(users))
	}
}

// A refresh of the ChatGPT card, as the Usage page's: reads waiting their
// turn past one read's time (subscriptionTimeout) are not cut short. The
// cards come in the accounts' order.
func TestUsageRefreshWaitsItsTurnUncut(t *testing.T) {
	users := codexAccounts(t, 400)
	old := subscriptionTimeout
	subscriptionTimeout = 3 * time.Second
	t.Cleanup(func() { subscriptionTimeout = old })
	// The first four rounds of six are each held 1.2s, so the rest wait
	// 4.8s or more for their turn, 1.8s past a read's 3s; each held read
	// has 1.8s to spare of its own 3s, and the rest answer at once.
	f := chatgptInFlightFake(t, func(f *usageInFlight) {
		if _, reqs := f.counts(); reqs <= 4*usageReadsAtOnce {
			time.Sleep(1200 * time.Millisecond)
		}
	})
	forgetUsageReadings()
	start := time.Now()
	subs, _, _ := refreshCards(context.Background(), "codex", "")
	took := time.Since(start)
	got := map[string]SubscriptionQuota{}
	var order []string
	for _, q := range subs {
		if q.Provider == "codex" {
			got[q.User] = q
			order = append(order, q.User)
		}
	}
	if failed := unread(users, got); len(failed) > 0 {
		t.Errorf("%d of %d accounts not read in %s:\n%s", len(failed), len(users), took, shortList(failed))
	}
	var want []string
	for _, l := range accountsOf("codex") {
		want = append(want, l.User)
	}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Errorf("cards in another order than the accounts':\n%v\nwant\n%v", order[:min(5, len(order))], want[:min(5, len(want))])
	}
	if most, _ := f.counts(); most > usageReadsAtOnce {
		t.Errorf("%d reads in flight to chatgpt.com at once, want %d at most", most, usageReadsAtOnce)
	}
}

// A small refresh is as quick as before: six accounts are read all at
// once, none waiting for another.
func TestUsageReadsOfAFewAccountsGoTogether(t *testing.T) {
	users := codexAccounts(t, usageReadsAtOnce-1)
	// each account's first read is held until every account's is in
	// flight: one waiting behind another holds them all to the deadline
	deadline := time.Now().Add(5 * time.Second)
	f := chatgptInFlightFake(t, func(f *usageInFlight) {
		if _, reqs := f.counts(); reqs > len(users) {
			return
		}
		for time.Now().Before(deadline) {
			if most, _ := f.counts(); most >= len(users) {
				return
			}
			time.Sleep(time.Millisecond)
		}
	})
	forgetUsageReadings()
	start := time.Now()
	u := LoginUsage(context.Background(), "codex")
	if failed := unread(users, u); len(failed) > 0 {
		t.Errorf("%d of %d accounts not read:\n%s", len(failed), len(users), shortList(failed))
	}
	if most, _ := f.counts(); most != len(users) {
		t.Errorf("%d reads in flight at most, want all %d together", most, len(users))
	}
	if took := time.Since(start); took >= 5*time.Second {
		t.Errorf("took %s: a read waited for another", took)
	}
}

// queueDeadline's clock stands while a read waits for a slot, starts over
// once none waits, and ends at its longest whatever happens.
func TestQueueDeadline(t *testing.T) {
	ended := func(ctx context.Context, within time.Duration) bool {
		select {
		case <-ctx.Done():
			return true
		case <-time.After(within):
			return false
		}
	}
	t.Run("stands while queued", func(t *testing.T) {
		ctx, cancel := withQueueDeadline(context.Background(), 50*time.Millisecond, time.Minute)
		defer cancel()
		resume := queued(ctx)
		if ended(ctx, 300*time.Millisecond) {
			t.Fatalf("ended while a read waited its turn: %v", ctx.Err())
		}
		resume()
		resume() // once only
		if !ended(ctx, 10*time.Second) {
			t.Fatal("didn't end once nothing waited")
		}
		if ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("err %v", ctx.Err())
		}
	})
	t.Run("longest", func(t *testing.T) {
		ctx, cancel := withQueueDeadline(context.Background(), time.Minute, 50*time.Millisecond)
		defer cancel()
		defer queued(ctx)()
		if !ended(ctx, 10*time.Second) {
			t.Fatal("waited past its longest")
		}
		if ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("err %v", ctx.Err())
		}
	})
	t.Run("values and cancel", func(t *testing.T) {
		type k struct{}
		ctx, cancel := withQueueDeadline(context.WithValue(context.Background(), k{}, "v"), time.Minute, time.Minute)
		child, stop := context.WithCancel(netproxy.With(ctx, ""))
		defer stop()
		if child.Value(k{}) != "v" || child.Value(queueDeadlineKey{}) == nil {
			t.Fatal("values lost")
		}
		cancel()
		if !ended(child, 10*time.Second) || child.Err() != context.Canceled {
			t.Fatalf("child err %v", child.Err())
		}
	})
}

// A read inside another of the same host takes no slot of its own: with
// every slot taken, it would wait for itself.
func TestUsageSlotNotTakenTwice(t *testing.T) {
	l := Login{Agent: "plugin:test-nested", User: "a"}
	var held context.Context
	for range usageReadsAtOnce {
		ctx, release, ok := takeUsageSlot(context.Background(), l)
		if !ok {
			t.Fatal("no slot")
		}
		t.Cleanup(release)
		held = ctx
	}
	inner, cancel := context.WithTimeout(held, 5*time.Second)
	defer cancel()
	if _, _, ok := takeUsageSlot(inner, l); !ok {
		t.Fatal("a read inside another of the same host waited for a slot")
	}
	// another host's slots are its own
	if _, release, ok := takeUsageSlot(inner, Login{Agent: "plugin:test-other", User: "a"}); !ok {
		t.Fatal("another host's read waited")
	} else {
		release()
	}
}
