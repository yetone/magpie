package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// priceSmall gives the smart group's two members a price: b/big a strong
// model's, a/small a cheap one's.
func priceSmall(t *testing.T) {
	t.Helper()
	f := func(v float64) *float64 { return &v }
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"b/big":   {Input: f(5), Output: f(25), CacheRead: f(0.5), CacheWrite: f(6.25)},
		"a/small": {Input: f(0.1), Output: f(0.4), CacheRead: f(0.01), CacheWrite: f(0.1)},
	}}); err != nil {
		t.Fatal(err)
	}
}

// What the rest of a turn costs moving down: the cheap member writes the
// conversation once, and the strong member's cache pays on the way back
// only for what it grew by while it is still kept, for all of it once it
// is not; under cacheWorth neither caches it.
func TestStepDownCost(t *testing.T) {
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
	priceSmall(t)
	big := []provider.Member{{ID: "b/big", Path: []string{"b/big"}, Provider: provider.Provider{ID: "b"}, Model: "big"}}
	small := []provider.Member{{ID: "a/small", Path: []string{"a/small"}, Provider: provider.Provider{ID: "a"}, Model: "small"}}
	at := time.Date(2026, 11, 27, 10, 4, 0, 0, time.Local)
	onBig := turnRule{use: "b/big", n: 1, at: at, input: 40_000, size: 40_000, by: answeredBy{model: "big", rest: "b"}}
	shape := turnShape{answers: 4, steps: 2, out: 300}
	hour := onBig
	hour.hour = hourCache{tokens: 40_000, at: at}
	tiny := onBig
	tiny.input, tiny.size = 800, 800
	for _, c := range []struct {
		name       string
		tr         turnRule
		now        time.Time
		stay, move float64
	}{
		// 2×(40K×0.5 + 10K×6.25 + 300×25) against 40K×0.1 + 40K×0.01 +
		// 2×(10K×0.1 + 300×0.4) + 20K×(6.25−0.5)
		{"kept", onBig, at.Add(time.Minute), 0.18, 0.12164},
		// + 40K×(6.25−0.5): gone from big's cache when a turn comes back
		{"gone", onBig, at.Add(cacheCold + time.Second), 0.18, 0.35164},
		{"kept for the hour", hour, at.Add(cacheCold + time.Second), 0.18, 0.12164},
		// 2×(800×5 + 200×5 + 300×25) against 800×0.1 + 800×0.1 + 2×(200×0.1 + 300×0.4)
		{"too short to cache", tiny, at.Add(time.Minute), 0.025, 0.00044},
	} {
		cost := stepDownCost(big, small, c.tr, shape, c.now)
		if cost == nil || cost.Steps != 2 || !near(cost.Stay, c.stay) || !near(cost.Move, c.move) {
			t.Errorf("%s: %+v, want stay %v move %v", c.name, cost, c.stay, c.move)
		}
	}
	// answered by another member, or no price: nothing known
	other := onBig
	other.by = answeredBy{model: "small", rest: "a"}
	if cost := stepDownCost(big, small, other, shape, at); cost != nil {
		t.Errorf("answered elsewhere: %+v", cost)
	}
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	if cost := stepDownCost(big, small, onBig, shape, at); cost != nil {
		t.Errorf("no price: %+v", cost)
	}
}

// A turn the decision model took to be hard goes to the strong member;
// once its tool rounds change files with nothing failing, the rest of it
// goes to the easy rule's member, which costs less, and the trace says
// why and what it was reckoned to save. It stays there, a stuck round
// still moves it back up, and it never moves down a second time.
func TestStepDownWithinATurn(t *testing.T) {
	s, c, _, _ := smartRuled(t, "")
	priceSmall(t)
	c.set("1", 0)
	words := "refactor the parser into two files"
	out, r := postOK(t, s, "cc", toolChat(words))
	if !strings.Contains(out, "from kb") || r.Rule == nil || r.Rule.Use != "b/big" {
		t.Fatalf("turn start: %s %+v", out, r.Rule)
	}
	rounds := [][2]string{{"cat parser.go", "package parser"}, {"sed -i 's/Parse/parse/' parser.go", ""}}
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || !r.Rule.Held || r.Rule.Down != nil {
		t.Fatalf("two rounds, too few to judge by: %s %+v", out, r.Rule)
	}
	rounds = append(rounds, [2]string{"go build ./...", ""})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	dn := r.Rule.Down
	if !strings.Contains(out, "from ka") || r.Rule.Use != "a/small" || r.Rule.N != 2 || r.Rule.Held || dn == nil ||
		dn.N != 1 || dn.From != "b/big" || dn.Why != "settled" || dn.Cost == nil || dn.Cost.Move >= dn.Cost.Stay || dn.Cost.Steps != 3 {
		t.Fatalf("files changed, nothing failing: %s %+v %+v", out, r.Rule, dn)
	}
	rounds = append(rounds, [2]string{"go vet ./...", ""})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from ka") || r.Rule.Use != "a/small" || !r.Rule.Held || r.Rule.Down == nil || r.Rule.Step != nil {
		t.Fatalf("held: %s %+v", out, r.Rule)
	}
	fail := "--- FAIL: TestParse\npanic: runtime error: index out of range [3]\n\ngoroutine 7 [running]:\nmain.parse(/src/a.go:12)"
	rounds = append(rounds, [2]string{"go test ./...", fail}, [2]string{"go test ./...", strings.Replace(fail, "[3]", "[4]", 1)})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || r.Rule.Step == nil || r.Rule.Step.From != "a/small" || r.Rule.Down == nil {
		t.Fatalf("stuck after the move down: %s %+v", out, r.Rule)
	}
	rounds = append(rounds, [2]string{"sed -i 's/3/4/' parser.go", ""}, [2]string{"go build ./...", ""}, [2]string{"go vet ./...", ""})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || !r.Rule.Held || r.Rule.Step == nil || r.Rule.Down == nil {
		t.Fatalf("once a turn: %s %+v", out, r.Rule)
	}
}

func TestStepDownNotWhen(t *testing.T) {
	clean := [][2]string{{"cat parser.go", "package parser"}, {"sed -i 's/Parse/parse/' parser.go", ""}, {"go build ./...", ""}}
	for _, c := range []struct {
		name, aff, answer, want string
		unpriced                bool
		wait                    time.Duration
		rounds                  [][2]string
	}{
		{"reads", "", "1", "kb", false, 0, [][2]string{{"cat a.go", "package a"}, {"grep -n parse a.go", "12: parse"}, {"ls", "a.go"}}},
		{"a failure", "", "1", "kb", false, 0, [][2]string{{"sed -i 's/a/b/' a.go", ""}, {"cargo build", "error[E0308]: mismatched types at /tmp/a/src/lib.rs:12"}, {"go vet ./...", ""}}},
		{"no price", "", "1", "kb", true, 0, clean},
		// the strong member's cache gone by the time a turn comes back:
		// writing it all again there costs more than three steps save
		{"a long turn", "", "1", "kb", false, cacheCold + time.Minute, clean},
		{"strict", provider.AffinityStrict, "1", "kb", false, 0, clean},
		{"already easy", "", "2", "ka", false, 0, clean},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, cls, _, wait := smartRuled(t, c.aff)
			if !c.unpriced {
				priceSmall(t)
			}
			cls.set(c.answer, 0)
			postOK(t, s, "cc", toolChat("refactor the parser"))
			wait(c.wait)
			out, r := postOK(t, s, "cc", toolChat("refactor the parser", c.rounds...))
			if !strings.Contains(out, "from "+c.want) || r.Rule == nil || r.Rule.Down != nil {
				t.Fatalf("%s %+v", out, r.Rule)
			}
		})
	}
}

// A turn the decision model took to be easy and that got stuck moves up
// to the strong member; once that member's tool rounds change files with
// nothing failing, the rest of the turn comes back down, as Shift-1 hands
// a turn back after a few requests, and the trace names that move alone.
// Stuck again, it moves up again, and there it stays: a turn moves down
// once.
func TestStepDownAfterAStepUp(t *testing.T) {
	s, c, _, _ := smartRuled(t, "")
	priceSmall(t)
	c.set("2", 0)
	words := "make the tests pass"
	fail := "--- FAIL: TestParse\npanic: runtime error: index out of range [3]\n\ngoroutine 7 [running]:\nmain.parse(/src/a.go:12)"
	again := strings.Replace(fail, "[3]", "[4]", 1)
	out, r := postOK(t, s, "cc", toolChat(words))
	if !strings.Contains(out, "from ka") || r.Rule == nil || r.Rule.Use != "a/small" {
		t.Fatalf("turn start: %s %+v", out, r.Rule)
	}
	rounds := [][2]string{{"go test ./...", fail}, {"cat a.go", "package main"}, {"go test ./...", again}}
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || r.Rule.Step == nil || r.Rule.Down != nil {
		t.Fatalf("stuck: %s %+v", out, r.Rule)
	}
	rounds = append(rounds, [2]string{"sed -i 's/3/4/' a.go", ""})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || !r.Rule.Held || r.Rule.Step == nil || r.Rule.Down != nil {
		t.Fatalf("a failure among the latest results: %s %+v", out, r.Rule)
	}
	// a command with no output holds no place among the latest results:
	// these push the failures out
	clean := [][2]string{{"go test ./...", "ok  \texample.com/a\t0.012s"}, {"go test -count=1 ./...", "ok  \texample.com/a\t0.011s"}, {"cat a.go", "package main"}, {"sed -i 's/4/5/' a.go", ""}}
	rounds = append(rounds, clean...)
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	dn := r.Rule.Down
	if !strings.Contains(out, "from ka") || r.Rule.Use != "a/small" || r.Rule.N != 2 || r.Rule.Held || r.Rule.Step != nil || dn == nil ||
		dn.From != "b/big" || dn.Why != "settled" || dn.Cost == nil || dn.Cost.Move >= dn.Cost.Stay {
		t.Fatalf("settled on the strong member: %s %+v %+v", out, r.Rule, dn)
	}
	rounds = append(rounds, [2]string{"go test ./...", "ok"})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from ka") || !r.Rule.Held || r.Rule.Step != nil || r.Rule.Down == nil {
		t.Fatalf("held after the move down: %s %+v", out, r.Rule)
	}
	rounds = append(rounds, [2]string{"go test ./...", fail}, [2]string{"go test ./...", again})
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || r.Rule.Held || r.Rule.Step == nil || r.Rule.Step.From != "a/small" || r.Rule.Down == nil {
		t.Fatalf("stuck again: %s %+v", out, r.Rule)
	}
	rounds = append(rounds, clean...)
	out, r = postOK(t, s, "cc", toolChat(words, rounds...))
	if !strings.Contains(out, "from kb") || r.Rule.Use != "b/big" || !r.Rule.Held || r.Rule.Step == nil || r.Rule.Down == nil {
		t.Fatalf("once a turn: %s %+v", out, r.Rule)
	}
}
