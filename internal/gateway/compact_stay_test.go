package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// pricedPair prices b/big and a/small for compactStays, both taking a
// million tokens.
func pricedPair(t *testing.T, big, small settings.ModelPrice) []provider.Member {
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
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{"b/big": big, "a/small": small}}); err != nil {
		t.Fatal(err)
	}
	return []provider.Member{
		{ID: "a/small", Path: []string{"a/small"}, Provider: provider.Provider{ID: "a"}, Model: "small", At: 0},
		{ID: "b/big", Path: []string{"b/big"}, Provider: provider.Provider{ID: "b"}, Model: "big", At: 1},
	}
}

func price(in, out, read, write float64) settings.ModelPrice {
	f := func(v float64) *float64 { return &v }
	return settings.ModelPrice{Input: f(in), Output: f(out), CacheRead: f(read), CacheWrite: f(write)}
}

// An agent's compaction stays on the member the conversation is on while
// reading the history from its cache and writing the summary there costs
// no more than the compaction rule's member writing all of it afresh: an
// Opus-priced conversation 150K long does (the summary every later turn
// reads is then the strong model's), one 50K long doesn't. A cold cache,
// a group that doesn't keep conversations, a member too small for it, a
// cache on another member or an unknown price leave it to the rule, as
// before prices were looked at.
func TestCompactStays(t *testing.T) {
	ms := pricedPair(t, price(5, 25, 0.5, 6.25), price(1, 5, 0.1, 1.25))
	g := provider.Group{ID: "r", Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{
		{Use: "a/small", Compact: true}, {Use: "b/big", Intent: provider.IntentHard}, {Use: "a/small", Intent: provider.IntentEasy},
	}}
	at := time.Date(2026, 11, 27, 10, 4, 0, 0, time.Local)
	onBig := func(input int) turnRule {
		return turnRule{use: "b/big", n: 2, at: at, input: input, intent: provider.IntentHard, size: input, by: answeredBy{model: "big", rest: "b"}}
	}
	hit := func() *RuleHit { return &RuleHit{N: 1, Use: "a/small", Compact: true} }
	for _, c := range []struct {
		name       string
		input      int
		keep       bool
		stay, move float64
	}{
		// 150K×0.5 + 1K×6.25 + 4K×25 against 151K×1.25 + 4K×5
		{"long stays", 150_000, true, 0.18125, 0.20875},
		// 50K×0.5 + 1K×6.25 + 4K×25 against 51K×1.25 + 4K×5
		{"short moves", 50_000, false, 0.13125, 0.08375},
	} {
		keep, cost := compactStays(g, ms, nil, onBig(c.input), hit(), c.input+1000, at.Add(time.Minute))
		if keep != c.keep || cost == nil || cost.Steps != 1 || !near(cost.Stay, c.stay) || !near(cost.Move, c.move) {
			t.Errorf("%s: %v %+v, want %v stay %v move %v", c.name, keep, cost, c.keep, c.stay, c.move)
		}
	}
	none := func(name string, g provider.Group, ctx map[string]int, tr turnRule, now time.Time) {
		t.Helper()
		if keep, cost := compactStays(g, ms, ctx, tr, hit(), 151_000, now); keep || cost != nil {
			t.Errorf("%s: %v %+v", name, keep, cost)
		}
	}
	none("cold", g, nil, onBig(150_000), at.Add(cacheCold+time.Second))
	turn := g
	turn.Affinity = provider.AffinityTurn
	none("within a turn", turn, nil, onBig(150_000), at.Add(time.Minute))
	none("too small", g, map[string]int{"b/big": 128_000}, onBig(150_000), at.Add(time.Minute))
	other := onBig(150_000)
	other.by = answeredBy{model: "small", rest: "a"}
	none("answered elsewhere", g, nil, other, at.Add(time.Minute))
	gone := g
	gone.Rules = []provider.Rule{{Use: "a/small", Compact: true}, {Use: "a/small", Intent: provider.IntentHard}}
	none("its rule changed", gone, nil, onBig(150_000), at.Add(time.Minute))
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	none("unpriced", g, nil, onBig(150_000), at.Add(time.Minute))
}

// Through the gateway, in a group with the smart template's rules: a
// compaction after a hard turn stays on the strong member when that is
// no dearer (a Sonnet-priced conversation 50K long against a Haiku-priced
// one), goes to the cheap one when it is (a very cheap one), and with no
// prices goes where its rule says, as before. The trace says which and
// what each was taken to cost.
func TestCompactionStaysWhereTheCacheIs(t *testing.T) {
	for _, c := range []struct {
		name       string
		big, small *settings.ModelPrice
		from, use  string
		stay, left bool
	}{
		{"cheaper to stay", ptr(price(3, 15, 0.3, 3.75)), ptr(price(1, 5, 0.1, 1.25)), "kb", "b/big", true, false},
		{"cheaper to move", ptr(price(5, 25, 0.5, 6.25)), ptr(price(0.1, 0.4, 0.01, 0.1)), "ka", "a/small", false, true},
		{"unpriced", nil, nil, "ka", "a/small", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			now := time.Date(2026, 11, 27, 10, 4, 0, 0, time.Local)
			ruleClock = func() time.Time { return now }
			t.Cleanup(func() { ruleClock = time.Now })
			s, _, _, cls := intented(t,
				provider.Rule{Use: "a/small", Compact: true},
				provider.Rule{Use: "b/big", Intent: provider.IntentHard},
				provider.Rule{Use: "a/small", Intent: provider.IntentEasy},
			)
			if c.big != nil {
				if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{"b/big": *c.big, "a/small": *c.small}}); err != nil {
					t.Fatal(err)
				}
			}
			cls.set("1", 0)
			first := "the parser deadlocks under load, find out why"
			if out, r := postOK(t, s, "cc", chat(first, nil, 0, "")); !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" {
				t.Fatalf("turn 1: %s %+v", out, r.Rule)
			}
			turnRules.Lock()
			for k, tr := range turnRules.m {
				tr.input, tr.size = 50_000, 50_000 // as the vendor counted a long conversation
				turnRules.m[k] = tr
			}
			turnRules.Unlock()
			now = now.Add(30 * time.Second)
			body := `{"model":"group/r","messages":[` +
				`{"role":"system","content":"You are a helpful AI assistant tasked with summarizing conversations."},` +
				`{"role":"user","content":` + quote(first) + `},{"role":"assistant","content":"done"},` +
				`{"role":"user","content":"Your task is to create a detailed summary of the conversation so far, paying close attention to the user's explicit requests."}]}`
			out, r := postOK(t, s, "cc", body)
			if !strings.Contains(out, "from "+c.from) || r.Rule == nil || !r.Rule.Compact || r.Rule.Use != c.use || (r.Rule.Stay != nil) != c.stay || (r.Rule.Left != nil) != c.left {
				t.Fatalf("compaction: %s %+v", out, r.Rule)
			}
			if c.stay && (r.Rule.Stay.Use != "a/small" || r.Rule.Stay.N != 1 || r.Rule.N != 2 || r.Rule.Stay.Cost == nil || r.Rule.Stay.Cost.Stay > r.Rule.Stay.Cost.Move) {
				t.Fatalf("stay: %+v %+v", r.Rule, r.Rule.Stay)
			}
			if c.left && r.Rule.Left.Move >= r.Rule.Left.Stay {
				t.Fatalf("left: %+v", r.Rule.Left)
			}
		})
	}
}

// A compaction rule of the user's own is followed whatever the cache
// (cx2333 on Discord): a group sends its turns to a group in it and its
// compactions to a model of their own, and Codex's automatic compaction,
// asked seconds after a turn with the conversation long and cached, is
// written by that model as one asked for by hand later is, though the
// member the conversation is on would write it for less.
func TestUsersCompactionRuleIsFollowed(t *testing.T) {
	const ask = "You are performing a CONTEXT CHECKPOINT COMPACTION. Create a handoff summary for another LLM that will resume the task."
	for _, wait := range []time.Duration{10 * time.Second, 2 * cacheCold} {
		for _, stays := range []string{"", provider.AffinitySession} {
			t.Run(fmt.Sprintf("after %s stays=%q", wait, stays), func(t *testing.T) {
				fresh(t)
				now := time.Date(2026, 12, 29, 10, 4, 0, 0, time.Local)
				ruleClock = func() time.Time { return now }
				t.Cleanup(func() { ruleClock = time.Now })
				a, b, x := &sealer{name: "a"}, &sealer{name: "b"}, &sealer{name: "x"}
				stayUpstreams(t, a, b, x)
				stayGroup(t, provider.Group{ID: "sub", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered})
				stayGroup(t, provider.Group{ID: "r", Members: []string{"group/sub", "x/m"}, Routing: provider.Ordered, Affinity: stays,
					Rules: []provider.Rule{{Use: "x/m", Compact: true}, {Use: "group/sub", Tokens: 1}}})
				if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
					"a/m": price(1.25, 10, 0.125, 1.25), "b/m": price(1.25, 10, 0.125, 1.25), "x/m": price(0.3, 2.5, 0.03, 0.3)}}); err != nil {
					t.Fatal(err)
				}
				s := New()
				items := []string{rUser("the parser deadlocks under load, find out why")}
				if who, r := stayAsk(t, s, "cx", "You are Codex.", items...); who != "a" {
					t.Fatalf("the turn on %s: %+v", who, r.Rule)
				}
				turnRules.Lock()
				for k, tr := range turnRules.m {
					tr.n, tr.use = 2, "group/sub"        // what the rule for the turns decided
					tr.input, tr.size = 250_000, 250_000 // as the vendor counted a long conversation
					turnRules.m[k] = tr
				}
				turnRules.Unlock()
				now = now.Add(wait)
				who, r := stayAsk(t, s, "cx", "You are Codex.", append(items, rSaid("a lock is taken twice"), rUser(ask))...)
				if who != "x" || r.Rule == nil || !r.Rule.Compact || r.Rule.Use != "x/m" || r.Rule.Stay != nil || r.Rule.Left != nil {
					t.Errorf("the compaction on %s: %+v", who, r.Rule)
				}
			})
		}
	}
}
