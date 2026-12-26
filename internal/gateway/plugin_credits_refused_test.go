package gateway

import (
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// #9534: a plugin's account whose window says it goes on on credits, its
// window used up, was rested a minute ("credits") on every refusal out of
// quota and asked again, till the window renewed: the vendor can keep
// refusing with credits held (auto-deduct off, or credits that don't pay
// for the model). Refused again once that minute is over, it now rests
// as an account with no credits does: till the window renews, or the
// time the refusal names, the model's alone when the refusal names it.
// It is no longer asked again at once while that rest stands. An answer
// between starts over, and a Codex account keeps its minute.
func TestPluginCreditsRefusedAgainRestsTillTheWindow(t *testing.T) {
	fresh(t)
	s := New()
	old, oldStale, oldOut := allowances, staleAllowance, codexMayBeUsedUp
	t.Cleanup(func() { allowances, staleAllowance, codexMayBeUsedUp = old, oldStale, oldOut })
	staleAllowance = func(string, string) {} // nothing is read again here
	codexMayBeUsedUp = func(string) {}
	now := time.Now()
	back := now.Add(3 * time.Hour)
	week := provider.PluginAllowanceForTest([]byte(`{"windows":[{"name":"5 hours","used":100,"span":18000,"resetsAt":"`+back.UTC().Format(time.RFC3339)+`","credits":true}]}`), now)
	if !week.OnCredits() || week.Full("m1", 100, now).IsZero() {
		t.Fatalf("reading = %+v, want a used-up window on credits", week)
	}
	allowances = func(agent string) map[string]provider.Allowance {
		switch agent {
		case "plugin:mm":
			return map[string]provider.Allowance{"me@example.com": week}
		case "codex":
			return map[string]provider.Allowance{"me@example.com": {{Used: 100, Resets: back, Span: 5 * time.Hour, Credits: true}}}
		}
		return nil
	}
	plugin := candidate{p: provider.Provider{ID: "mm", Account: &provider.Account{Agent: "plugin:mm", User: "me@example.com"}}, model: "m1", rest: "mm@me@example.com"}
	codex := candidate{p: provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: "me@example.com"}}, model: "gpt-5.5", rest: "codex@me@example.com"}
	if !plugin.onCredits() || !codex.onCredits() {
		t.Fatal("not on credits")
	}
	out := []byte(`{"error":{"message":"You've hit your usage limit"}}`)
	timed := []byte(`{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","resets_in_seconds":3600}}`)
	named := []byte(`{"error":{"message":"You've hit your usage limit for m1"}}`)
	for _, b := range [][]byte{out, timed, named} {
		if f := failure(http.StatusTooManyRequests, b); f != failQuota {
			t.Fatalf("%s reads as %s, want %s", b, f, failQuota)
		}
	}
	// the minute's rest over, as if a minute went by
	over := func(id string) {
		restingUntil.Lock()
		restingUntil.m[id] = time.Now().Add(-time.Second)
		restingUntil.Unlock()
	}
	refuse := func(c candidate, body []byte) Rest {
		return s.restAfter(&c, http.StatusTooManyRequests, http.Header{}, body)
	}
	near := func(r Rest, by string, want time.Duration) bool {
		return r.By == by && restNear(time.Until(r.Until), want, time.Minute)
	}
	// each case starts with nothing resting, whatever the one before left
	clean := func(t *testing.T) {
		t.Cleanup(func() {
			for _, id := range []string{plugin.restKey(), plugin.restID(), codex.restKey()} {
				clearRest(id)
			}
		})
	}

	t.Run("window", func(t *testing.T) {
		clean(t)
		r := refuse(plugin, out)
		if !near(r, "credits", fallbackCooldown) || r.Key != plugin.restKey() {
			t.Fatalf("first refusal: rests %v by %s under %s, want %v by credits", time.Until(r.Until).Round(time.Second), r.By, r.Key, fallbackCooldown)
		}
		if !creditsAgain(&plugin, http.StatusTooManyRequests, out) {
			t.Fatal("first refusal: not asked again at once")
		}
		// asked again while the minute stands (creditsAgain, or the last
		// one left) 30s on: it keeps the minute's end, not a new minute
		restingUntil.Lock()
		restingUntil.m[plugin.restKey()] = time.Now().Add(30 * time.Second)
		restingUntil.Unlock()
		r = refuse(plugin, out)
		if r.By != "credits" || time.Until(r.Until) > 31*time.Second {
			t.Fatalf("asked again within the minute: rests %v by %s, want the 30s left", time.Until(r.Until).Round(time.Second), r.By)
		}
		over(plugin.restKey())
		r = refuse(plugin, out)
		if !near(r, "window", 3*time.Hour) || r.Key != plugin.restKey() {
			t.Fatalf("refused again after the minute: rests %v by %s under %s, want 3h by window", time.Until(r.Until).Round(time.Second), r.By, r.Key)
		}
		if creditsAgain(&plugin, http.StatusTooManyRequests, out) {
			t.Fatal("held till its window renews, yet asked again at once")
		}
		renewed("plugin:mm", "me@example.com")
		if r, ok := restOf(plugin.restKey()); ok {
			t.Fatalf("still resting after its window renewed: %v by %s", time.Until(r.Until).Round(time.Second), r.By)
		}
	})
	t.Run("resets", func(t *testing.T) {
		clean(t)
		refuse(plugin, timed)
		over(plugin.restKey())
		if r := refuse(plugin, timed); !near(r, "resets", time.Hour) {
			t.Fatalf("refused again naming its reset: rests %v by %s, want 1h by resets", time.Until(r.Until).Round(time.Second), r.By)
		}
	})
	t.Run("model", func(t *testing.T) {
		clean(t)
		r := refuse(plugin, named)
		if r.By != "credits" || r.Key != plugin.restID() {
			t.Fatalf("first refusal naming the model: by %s under %s, want credits under %s", r.By, r.Key, plugin.restID())
		}
		over(plugin.restID())
		r = refuse(plugin, named)
		if !near(r, "window", 3*time.Hour) || r.Key != plugin.restID() {
			t.Fatalf("refused again naming the model: rests %v by %s under %s, want 3h by window under %s", time.Until(r.Until).Round(time.Second), r.By, r.Key, plugin.restID())
		}
		if _, ok := restOf(plugin.restKey()); ok {
			t.Fatal("the account rests for its model's refusal")
		}
	})
	t.Run("answered between", func(t *testing.T) {
		clean(t)
		refuse(plugin, out)
		clearRest(plugin.restKey()) // it answered
		if r := refuse(plugin, out); !near(r, "credits", fallbackCooldown) {
			t.Fatalf("refused after an answer: rests %v by %s, want the minute", time.Until(r.Until).Round(time.Second), r.By)
		}
	})
	t.Run("codex", func(t *testing.T) {
		clean(t)
		refuse(codex, out)
		over(codex.restKey())
		if r := refuse(codex, out); !near(r, "credits", fallbackCooldown) {
			t.Fatalf("a Codex account refused again: rests %v by %s, want the minute", time.Until(r.Until).Round(time.Second), r.By)
		}
		if !creditsAgain(&codex, http.StatusTooManyRequests, out) {
			t.Fatal("a Codex account is not asked again at once")
		}
	})
}
