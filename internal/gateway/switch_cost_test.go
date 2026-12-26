package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// twoPriced saves the smart group's two members, b/big and a/small, with
// a price each; hourly gives each a 1-hour cache write's price as well.
func twoPriced(t *testing.T, hourly bool) (big, small []provider.Member) {
	t.Helper()
	fresh(t)
	no := false
	for _, x := range []struct{ id, model string }{{"a", "small"}, {"b", "big"}} {
		if err := provider.Save(provider.Provider{ID: x.id, Name: strings.ToUpper(x.id), Key: "k" + x.id, Models: []string{x.model}, Chat: "http://127.0.0.1:9/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(x.id, "http://127.0.0.1:9/v1", []catalog.Model{{ID: x.model, Context: 1_000_000, ImageInput: &no}}); err != nil {
			t.Fatal(err)
		}
	}
	f := func(v float64) *float64 { return &v }
	b := settings.ModelPrice{Input: f(5), Output: f(25), CacheRead: f(0.5), CacheWrite: f(6.25)}
	a := settings.ModelPrice{Input: f(0.1), Output: f(0.4), CacheRead: f(0.01), CacheWrite: f(0.1)}
	if hourly {
		b.CacheWrite1h, a.CacheWrite1h = f(10), f(0.2)
	}
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{"b/big": b, "a/small": a}}); err != nil {
		t.Fatal(err)
	}
	return []provider.Member{{ID: "b/big", Path: []string{"b/big"}, Provider: provider.Provider{ID: "b"}, Model: "big"}},
		[]provider.Member{{ID: "a/small", Path: []string{"a/small"}, Provider: provider.Provider{ID: "a"}, Model: "small"}}
}

// A conversation the vendor keeps for an hour is written at the 1-hour
// price, on the member it moves to and on the one it comes back to; one
// the member it moves to answered a few minutes before is read from that
// member's cache, all but what it grew by since, and written in full once
// that cache is gone.
func TestMoveCostHourAndBefore(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 4, 0, 0, time.Local)
	shape := turnShape{answers: 4, steps: 2, out: 300}
	onBig := turnRule{use: "b/big", n: 1, at: at, input: 40_000, size: 40_000, by: answeredBy{model: "big", rest: "b"}}

	big, small := twoPriced(t, true)
	hour := onBig
	hour.hour = hourCache{tokens: 40_000, at: at}
	// 2×(40K×0.5 + 10K×10 + 300×25) against 40K×0.2 + 40K×0.01 +
	// 2×(10K×0.2 + 300×0.4) + 20K×(10−0.5)
	if c := stepDownCost(big, small, hour, shape, at.Add(time.Minute)); c == nil || !near(c.Stay, 0.255) || !near(c.Move, 0.20264) {
		t.Errorf("an hour's cache: %+v", c)
	}
	// stayCost takes the hour to keep it for a turn coming back too
	if c := stayCost(big, small, hour, shape, at.Add(time.Minute)); c == nil || !near(c.Move, 0.20264) {
		t.Errorf("an hour's cache, a new turn: %+v", c)
	}
	// with no hour, the 1-hour price is not paid, and a new turn coming
	// back finds big cold: 60K×(6.25−0.5) for it
	if c := stayCost(big, small, onBig, shape, at.Add(time.Minute)); c == nil || !near(c.Stay, 0.18) || !near(c.Move, 0.35164) {
		t.Errorf("five minutes: %+v", c)
	}
	// a vendor that keeps it an hour unread (a ChatGPT account,
	// DeepSeek) still has it too: only the growth, 20K×(6.25−0.5), is
	// written again, as a turn's own way down takes it
	for _, cold := range []time.Duration{chatGPTCold, deepseekCold} {
		long := onBig
		long.cold = cold
		if c := stayCost(big, small, long, shape, at.Add(time.Minute)); c == nil || !near(c.Stay, 0.18) || !near(c.Move, 0.12164) {
			t.Errorf("kept %v unread, a new turn: %+v", cold, c)
		}
		if c := stepDownCost(big, small, long, shape, at.Add(time.Minute)); c == nil || !near(c.Move, 0.12164) {
			t.Errorf("kept %v unread, within the turn: %+v", cold, c)
		}
	}

	big, small = twoPriced(t, false)
	before := onBig
	before.by.before = &priorAnswer{by: answeredBy{model: "small", rest: "a"}, at: at.Add(-2 * time.Minute), input: 30_000}
	// 30K of it read on small (×0.01), 10K written (×0.1), not 40K written
	if c := stepDownCost(big, small, before, shape, at.Add(time.Minute)); c == nil || !near(c.Move, 0.11894) {
		t.Errorf("small answered it before: %+v", c)
	}
	cold := before
	cold.by.before = &priorAnswer{by: answeredBy{model: "small", rest: "a"}, at: at.Add(-cacheCold), input: 30_000}
	if c := stepDownCost(big, small, cold, shape, at.Add(time.Minute)); c == nil || !near(c.Move, 0.12164) {
		t.Errorf("small's cache gone: %+v", c)
	}
	// big itself answered it before at another reasoning: nothing for small
	other := before
	other.by.before = &priorAnswer{by: answeredBy{model: "big", effort: "low", rest: "b"}, at: at, input: 30_000}
	if c := stepDownCost(big, small, other, shape, at.Add(time.Minute)); c == nil || !near(c.Move, 0.12164) {
		t.Errorf("another member before: %+v", c)
	}
}

// Who answered a conversation before is kept when the answer comes from
// another model, not when the same one answers again.
func TestRuleAnsweredKeepsWhoBefore(t *testing.T) {
	at := time.Date(2026, 11, 27, 10, 4, 0, 0, time.Local)
	now := at
	ruleClock = func() time.Time { return now }
	t.Cleanup(func() { ruleClock = time.Now })
	key := "test|before"
	turnRules.Lock()
	turnRules.m[key] = turnRule{use: "a/small", n: 2, at: at}
	turnRules.Unlock()
	t.Cleanup(func() {
		turnRules.Lock()
		delete(turnRules.m, key)
		turnRules.Unlock()
	})
	get := func() turnRule {
		turnRules.Lock()
		defer turnRules.Unlock()
		return turnRules.m[key]
	}
	small, big := candidate{model: "small", rest: "a"}, candidate{model: "big", rest: "b"}
	ruleAnswered(key, Usage{Input: 100, CacheRead: 20_000}, 0, &small)
	if tr := get(); tr.by.model != "small" || tr.by.before != nil {
		t.Fatalf("first answer: %+v", tr.by)
	}
	now = now.Add(time.Minute)
	ruleAnswered(key, Usage{Input: 21_000}, 0, &big)
	tr := get()
	if p := tr.by.before; tr.by.model != "big" || p == nil || p.by.model != "small" || p.input != 20_100 || !p.at.Equal(at) || p.by.before != nil {
		t.Fatalf("moved to big: %+v %+v", tr.by, p)
	}
	now = now.Add(time.Minute)
	ruleAnswered(key, Usage{Input: 100, CacheRead: 21_000}, 0, &big)
	if p := get().by.before; p == nil || p.by.model != "small" || p.input != 20_100 {
		t.Fatalf("big again: %+v", p)
	}
}

// A turn its rule moves off the model the conversation is cached on for
// a harder task, not for the cost, says in the trace what leaving the
// cache was reckoned to cost; no such word once the cache is cold, or
// with no price known.
func TestSwitchCostInTheTrace(t *testing.T) {
	for _, c := range []struct {
		name     string
		unpriced bool
		wait     time.Duration
		want     bool
	}{
		{"warm", false, 30 * time.Second, true},
		{"cold", false, cacheCold + time.Minute, false},
		{"no price", true, 30 * time.Second, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, cls, _, wait := smartRuled(t, "")
			if !c.unpriced {
				priceSmall(t)
			}
			cls.set("2", 0)
			first := "rename the helper in parser.go"
			if out, r := postOK(t, s, "cc", chat(first, nil, 0, "")); !strings.Contains(out, "from ka") || r.Rule.Switch != nil {
				t.Fatalf("turn 1: %s %+v", out, r.Rule)
			}
			wait(c.wait)
			cls.set("1", 0)
			out, r := postOK(t, s, "cc", chat(first, []string{"now find out why the parser deadlocks under load"}, 0, ""))
			sw := r.Rule.Switch
			if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || r.Rule.Left != nil || r.Rule.Stay != nil || (sw != nil) != c.want {
				t.Fatalf("turn 2: %s %+v %+v", out, r.Rule, sw)
			}
			if c.want && (sw.From != "a/small" || sw.Move <= sw.Stay || sw.Steps < 1) {
				t.Fatalf("turn 2's switch: %+v", sw)
			}
		})
	}
}
