package agent

import (
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// Claude Code reads a settings window below 100000 as absent, so a small
// model's entry must use its accepted minimum instead of the larger default
func TestClaudeSmallWindowPlanUsesAcceptedMinimum(t *testing.T) {
	top, entries := claudePlan([]claudeBudget{
		{id: "large", window: 272000},
		{id: "small", window: 64000},
		{id: "below", window: 99999},
		{id: "minimum", window: 100000},
		{id: "above", window: 100001},
	}, 272000, nil)
	want := map[string]int{"small": 100000, "below": 100000, "minimum": 100000, "above": 100001}
	if top != 272000 || !reflect.DeepEqual(entries, want) {
		t.Fatalf("small-model windows: largest %d, entries %v; want largest 272000, entries %v", top, entries, want)
	}
	// The same bound applies to a small model listed with a 1M alias
	_, entries = claudePlan([]claudeBudget{{id: "large", window: 272000}, {id: "small[1m]", window: 64000, long: true}}, 272000, nil)
	if entries["small"] != 100000 {
		t.Fatalf("a small model's 1M alias got an ignored threshold: %v", entries)
	}
}

func TestClaudeCompactBoundsKeepUnset(t *testing.T) {
	for _, c := range []struct{ n, want int }{
		{-1, -1}, {0, 0}, {1, 100000}, {99999, 100000},
		{100000, 100000}, {100001, 100001}, {1000000, 1000000}, {1000001, 1000000},
	} {
		if got := claudeCompactCap(c.n); got != c.want {
			t.Errorf("window %d became %d, want %d", c.n, got, c.want)
		}
	}
}

func TestClaudeSmallWindowWritesAcceptedMinimum(t *testing.T) {
	home, path := desktopWindowSandbox(t)
	t.Setenv("PATH", "")
	if err := provider.Save(provider.Provider{ID: "small", Name: "Small", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"tiny"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("small", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "tiny", Context: 64000}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelCompacts("small", map[string]int{"tiny": 64000}); err != nil {
		t.Fatal(err)
	}
	a := claude(home)
	if err := a.Field("model").Set("v/plain"); err != nil {
		t.Fatal(err)
	}
	if err := claudeDesktop(home).Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		if got, _ := edit.GetJSON(path, budgetPath("small/tiny")); got != "100000" {
			t.Fatalf("Claude Code would ignore the small model's entry %q and use the larger default: %s", got, readFile(path))
		}
		if got, _ := edit.GetJSON(path, "autoCompactWindow"); got != "272000" {
			t.Fatalf("the larger default changed to %q", got)
		}
		if got := provider.CompactSet("small/tiny"); got != 64000 {
			t.Fatalf("the threshold saved in magpie changed to %d", got)
		}
	}
	check()
	before := readFile(path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check()
	if after := readFile(path); after != before {
		t.Fatalf("a second sync rewrote the bounded entry:\n%s\n%s", before, after)
	}
	// An entry the user wrote directly in Claude Code remains theirs
	if err := edit.SetJSON(path, edit.KV{Path: budgetPath("small/tiny"), Value: 80000}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got, _ := edit.GetJSON(path, budgetPath("small/tiny")); got != "80000" {
		t.Fatalf("the user's own entry became %q", got)
	}
}

func TestClaudeSmallTopWindowWritesAcceptedMinimum(t *testing.T) {
	home, path := desktopWindowSandbox(t)
	t.Setenv("PATH", "")
	if err := provider.SetCompactAt(64000); err != nil {
		t.Fatal(err)
	}
	a := claude(home)
	if err := a.Field("model").Set("v/plain"); err != nil {
		t.Fatal(err)
	}
	if err := claudeDesktop(home).Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	if got, _ := edit.GetJSON(path, "autoCompactWindow"); got != "100000" {
		t.Fatalf("the top-level threshold is not accepted by Claude Code: %q", got)
	}
	s, err := TuneRead(home, "claude", TuneCompact, "claude-opus-5-5")
	if err != nil || s.Source != TuneLong || s.Value != "64000" {
		t.Fatalf("Long conversations lost the user's threshold: %+v, %v", s, err)
	}
	if err := claudeDesktop(home).Field("provider").Set(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := edit.GetJSON(path, "env."+claudeCompactEnv); got != "100000" {
		t.Fatalf("the single-model environment threshold is outside the same bounds: %q", got)
	}
}
