package usage

import (
	"testing"
	"time"
)

func TestPicked(t *testing.T) {
	for _, c := range []struct{ sent, served, want string }{
		{"auto", "accounts/fireworks/models/kimi-k2p6", "accounts/fireworks/models/kimi-k2p6"},
		{"openrouter/auto", "anthropic/claude-sonnet-4.5", "anthropic/claude-sonnet-4.5"},
		{"default", "claude-sonnet-4-5", "claude-sonnet-4-5"},
		{"free", "glm-4.7-flash", "glm-4.7-flash"},
		{"group/fast", "deepseek/deepseek-v4.1-flash", "deepseek/deepseek-v4.1-flash"},
		{"auto/fast", "glm-5", "glm-5"},
		// the router named itself, or nothing
		{"auto", "auto", ""},
		{"auto", "openrouter/auto", ""},
		{"auto", "", ""},
		{"", "glm-5", ""},
		// a model asked by its own name: dated, prefixed or swapped
		{"gpt-5", "gpt-5-2025-08-07", ""},
		{"claude-opus-4", "claude-sonnet-4", ""},
		{"autopilot-1", "glm-5", ""},
	} {
		if got := Picked(c.sent, c.served); got != c.want {
			t.Errorf("Picked(%q, %q) = %q, want %q", c.sent, c.served, got, c.want)
		}
	}
}

// A Models group tells the router its calls asked for, so the page can
// name it ("auto → …") and price and clear the router's calls from the
// row; a model asked by its own name has none, whatever its host.
func TestGroupAskedIsTheRouter(t *testing.T) {
	for _, c := range []struct {
		g          Group
		asked, are string
	}{
		{Group{ID: "fireworks-nexus/auto → accounts/fireworks/models/glm-5", Provider: "fireworks-nexus", Model: "accounts/fireworks/models/glm-5"}, "auto", "auto → accounts/fireworks/models/glm-5"},
		{Group{ID: "nexus/auto → glm-5 @ studio", Provider: "nexus", Model: "glm-5", Host: "studio"}, "auto", "auto → glm-5"},
		{Group{ID: "openrouter/openrouter/auto → x/y", Provider: "openrouter", Model: "x/y"}, "openrouter/auto", "openrouter/auto → x/y"},
		{Group{ID: "nexus/auto", Provider: "nexus", Model: "auto"}, "", "auto"},
		{Group{ID: "nexus/glm-5 @ studio", Provider: "nexus", Model: "glm-5", Host: "studio"}, "", "glm-5"},
		{Group{ID: "nexus/ → glm-5", Provider: "nexus", Model: "glm-5"}, "", "glm-5"},
	} {
		if a := c.g.Asked(); a != c.asked {
			t.Errorf("%q: Asked %q, want %q", c.g.ID, a, c.asked)
		}
		if n := c.g.PickedName(); n != c.are {
			t.Errorf("%q: PickedName %q, want %q", c.g.ID, n, c.are)
		}
	}
}

// The summary of a page's own calls (direct, the Requests page's ledger
// rows) groups a router's calls as the overview does.
func TestDirectCountsARoutersCallsByTheModelItPicked(t *testing.T) {
	resetUsageTest(t)
	now := time.Now()
	row := func(model, served string, in int) Row {
		return Row{Record: Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "nexus", Model: model, Served: served, Input: in, Status: 200}, Source: "log"}
	}
	s := direct(All, now, []Row{row("auto", "kimi-k2p6", 10), row("auto", "kimi-k2p6", 5), row("auto", "glm-5", 3), row("glm-5", "glm-5", 1)})
	got := map[string]int{}
	for _, g := range s.Models {
		got[g.ID+" | "+g.Model+" | "+g.Asked()] = g.Input
	}
	want := map[string]int{"nexus/auto → kimi-k2p6 | kimi-k2p6 | auto": 15, "nexus/auto → glm-5 | glm-5 | auto": 3, "nexus/glm-5 | glm-5 | ": 1}
	if len(got) != len(want) {
		t.Fatalf("models %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("models %v, want %v", got, want)
		}
	}
}
