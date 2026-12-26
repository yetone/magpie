package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

var easedRuns atomic.Int32

// mayne_wong on X (magpie 0.1.5515, agy-cli 0.1.204): an agy-cli account
// refused till a reset 115h on ("Individual quota reached. … Resets in
// 115h0m0s."), its model's window read less than full all along, had its
// plan upgraded, and every request was answered the kept refusal in a few
// milliseconds till magpie restarted. A reading that finds the window
// clearly roomier — used far less, or its reset far sooner — has the
// vendor asked once again; the rest itself stands (#2718).
func TestEasedReadingAsksARefusalsRestAgain(t *testing.T) {
	for _, tc := range []struct {
		name   string
		used   float64
		resets time.Duration
	}{
		{"the plan upgraded", 5, 115 * time.Hour},
		{"its reset sooner", 90, 5 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			// an agent no other test, nor an earlier run of this one, reads
			agent := fmt.Sprintf("plugin:agy-eased-%d", easedRuns.Add(1))
			const user, model = "me@example.com", "claude-opus-4-6"
			far := time.Now().Add(115 * time.Hour).Truncate(time.Second)
			var mu sync.Mutex
			used, resets := 90.0, far
			provider.LoginUsageVia(func(_ context.Context, ag string) map[string]provider.SubscriptionQuota {
				if ag != agent {
					return map[string]provider.SubscriptionQuota{}
				}
				mu.Lock()
				defer mu.Unlock()
				r := resets
				return map[string]provider.SubscriptionQuota{user: {Provider: ag, Windows: []provider.QuotaWindow{
					{Name: "Claude Opus 4.6", Model: model, Used: used, Span: 7 * 24 * time.Hour, ResetsAt: &r},
				}}}
			})
			t.Cleanup(func() { provider.LoginUsageVia(nil) })
			readAs := func(u float64, at time.Time) {
				t.Helper()
				mu.Lock()
				used, resets = u, at
				mu.Unlock()
				provider.StaleAllowance(agent, user)
				for deadline := time.Now().Add(10 * time.Second); ; {
					if a := provider.Allowances(agent)[user]; len(a) > 0 && a[0].Used == u && a[0].Resets.Equal(at) {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("the reading never said %v%% till %s", u, at.Format(time.TimeOnly))
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			readAs(90, far) // as read when the account was refused

			c := candidate{p: provider.Provider{ID: "agy-cli", Account: &provider.Account{Agent: agent, User: user}}, model: model, rest: "agy-cli@" + user}
			id := c.restID()
			restingUntil.Lock()
			restingUntil.m[id], restingUntil.note[id] = far, Rest{
				Why: failQuota, Status: http.StatusTooManyRequests, Until: far, By: "resets", Key: id, Model: model,
				agent: agent, user: user,
			}
			restingUntil.Unlock()
			t.Cleanup(func() { clearRest(id) })
			held := func() bool {
				_, _, ok := timedHeld([]candidate{c})
				return ok
			}
			if !held() {
				t.Fatal("refused till a named time: not held")
			}
			readAs(90, far)
			if !held() {
				t.Fatal("a reading alike let the hold go")
			}

			readAs(tc.used, time.Now().Add(tc.resets).Truncate(time.Second))
			for deadline := time.Now().Add(10 * time.Second); held(); {
				if time.Now().After(deadline) {
					t.Fatal("the window read clearly roomier, and the account is still held till the vendor's time: the vendor is never asked")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if _, ok := restOf(id); !ok {
				t.Fatal("the reading lifted the rest itself; only the hold is let go (#2718)")
			}
		})
	}
}

// A key whose own windows magpie reads is asked again so too: refused
// till the vendor's time while its window read 700 of 800, then read at
// 100 (its limit raised, or a reset bought), the vendor is asked once.
func TestEasedKeyReadingAsksItsRestAgain(t *testing.T) {
	fresh(t)
	provider.ForgetBalances()
	t.Cleanup(provider.ForgetBalances)
	old := keyAllowance
	keyAllowance = provider.KeyAllowance // the key's windows as read, here
	t.Cleanup(func() { keyAllowance = old })
	reset := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	var mu sync.Mutex
	used := 700
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		u := used
		mu.Unlock()
		fmt.Fprintf(w, `{"isValid":true,"mode":"quota_limited","status":"active","rate_limits":[{"window":"5h","limit":800,"used":%d,"remaining":%d,"reset_at":%q}]}`, u, 800-u, reset.Format(time.RFC3339))
	}))
	defer relay.Close()
	if err := provider.Save(provider.Provider{ID: "ke", Name: "KE", Key: "sk-e", Models: []string{"glm-5.2"},
		Chat: relay.URL + "/v1", BalanceURL: relay.URL + "/v1/usage"}); err != nil {
		t.Fatal(err)
	}
	saved, err := provider.Find("ke")
	if err != nil {
		t.Fatal(err)
	}
	c := perKey(*saved, "glm-5.2", provider.Chat)[0]
	t.Cleanup(func() { clearRest(c.restKey()); clearRest(c.restID()) })
	provider.KeyBalances(context.Background()) // read at 700 of 800
	refusal := []byte(fmt.Sprintf(`{"error":{"message":"Usage limit reached. Your usage will reset at %s UTC+8, upgrade for more","type":"rate_limit_exceeded"}}`,
		reset.In(zhipuZone).Format("2006-01-02 15:04:05")))
	r := (&Server{}).restAfter(&c, 429, http.Header{}, refusal)
	if r.Why != failQuota || r.By != "resets" {
		t.Fatalf("refused till %s: rests by %s (%s)", reset.Format(time.TimeOnly), r.By, r.Why)
	}
	held := func() bool {
		_, _, ok := timedHeld([]candidate{c})
		return ok
	}
	read := func(u int) {
		mu.Lock()
		used = u
		mu.Unlock()
		provider.ForgetBalances()
		provider.KeyBalances(context.Background())
	}
	read(700)
	if !held() {
		t.Fatal("a reading alike let the hold go")
	}
	read(100)
	if held() {
		t.Fatal("the key's window read clearly roomier, and it is still held till the vendor's time: the vendor is never asked")
	}
	if _, ok := restOf(r.Key); !ok {
		t.Fatal("the reading lifted the rest itself; only the hold is let go (#2718)")
	}
}

// A reading roomier for another model asks nothing of a rest whose own
// window it still finds full: Gemini's week read 90% then 5%, Opus's 99%
// throughout, and Opus, refused till its reset, stays held.
func TestEasedReadingLeavesAFullModelHeld(t *testing.T) {
	fresh(t)
	agent := fmt.Sprintf("plugin:agy-eased-%d", easedRuns.Add(1))
	const user, opus = "me@example.com", "claude-opus-4-6"
	far := time.Now().Add(115 * time.Hour).Truncate(time.Second)
	var mu sync.Mutex
	gemini := 90.0
	provider.LoginUsageVia(func(_ context.Context, ag string) map[string]provider.SubscriptionQuota {
		if ag != agent {
			return map[string]provider.SubscriptionQuota{}
		}
		mu.Lock()
		defer mu.Unlock()
		r := far
		return map[string]provider.SubscriptionQuota{user: {Provider: ag, Windows: []provider.QuotaWindow{
			{Name: "Claude Opus 4.6", Model: opus, Used: 99, Span: 7 * 24 * time.Hour, ResetsAt: &r},
			{Name: "Gemini 3 Pro", Model: "gemini-3-pro", Used: gemini, Span: 7 * 24 * time.Hour, ResetsAt: &r},
		}}}
	})
	t.Cleanup(func() { provider.LoginUsageVia(nil) })
	// ReadUsageNow comes back once the reading is told (done closes after
	// its hooks), so what the hold is then is what the reading left
	readAs := func(u float64) {
		t.Helper()
		mu.Lock()
		gemini = u
		mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if !provider.ReadUsageNow(ctx, agent, user) {
			t.Fatalf("the reading of Gemini at %v%% never came back", u)
		}
		if a := provider.Allowances(agent)[user]; len(a) != 2 || a[1].Used != u {
			t.Fatalf("read %+v, want Gemini at %v%%", a, u)
		}
	}
	readAs(90)
	c := candidate{p: provider.Provider{ID: "agy-cli", Account: &provider.Account{Agent: agent, User: user}}, model: opus, rest: "agy-cli@" + user}
	id := c.restID()
	restingUntil.Lock()
	restingUntil.m[id], restingUntil.note[id] = far, Rest{
		Why: failQuota, Status: http.StatusTooManyRequests, Until: far, By: "resets", Key: id, Model: opus,
		agent: agent, user: user,
	}
	restingUntil.Unlock()
	t.Cleanup(func() { clearRest(id) })
	readAs(5)
	if _, _, ok := timedHeld([]candidate{c}); !ok {
		t.Fatal("Gemini's week read roomier let Opus's hold go, its own window still full")
	}
}
