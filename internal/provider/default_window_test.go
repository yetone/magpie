package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// Long conversations' Default window (Mahiro on Discord: a choice beside
// 272K and Full window) tells each model the window its list gives by
// default, with no working window over it: GPT-6.2 Astra's 272K, not the
// 872K it takes at most (Full window), and a 1M model's 1M, not 272K. For
// every agent or for one agent alone, and either of the other two choices
// turns it off.
func TestDefaultWindowTellsEachModelsListedWindow(t *testing.T) {
	isolate(t)
	limitsHome(t)
	const url = "http://127.0.0.1:1/v1"
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: url, Models: []string{"gpt-6.2-astra", "long"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", url, []catalog.Model{
		{ID: "gpt-6.2-astra", Context: 272000, MaxContext: 872000},
		{ID: "long", Context: 1000000},
	}); err != nil {
		t.Fatal(err)
	}
	window := func(agent, id string) int {
		t.Helper()
		shown, _ := CatalogFor(agent)
		for _, e := range shown {
			if e.ID == id {
				return e.Context
			}
		}
		t.Fatalf("%s: no %s in %v", agent, id, ids(shown))
		return 0
	}
	// told: the catalog's window, then Long conversations' working window
	told := func(agent, id string) int {
		t.Helper()
		kind := agent
		if kind == "claude-desktop" {
			kind = "claude"
		}
		return settings.Load().ForAgent(kind).Working(window(agent, id))
	}
	check := func(when string, astra, long int, agents ...string) {
		t.Helper()
		for _, agent := range agents {
			if got := told(agent, "relay/gpt-6.2-astra"); got != astra {
				t.Errorf("%s: %s is told %d for Astra, want %d", when, agent, got, astra)
			}
			if got := told(agent, "relay/long"); got != long {
				t.Errorf("%s: %s is told %d for the 1M model, want %d", when, agent, got, long)
			}
		}
	}
	check("magpie's default", 272000, 272000, "codex", "claude")

	if err := SetDefaultWindow(); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); !s.FullContext || !s.DefaultWindow {
		t.Fatalf("Default window saved as fullContext %v, defaultWindow %v", s.FullContext, s.DefaultWindow)
	}
	check("Default window", 272000, 1000000, "codex", "claude", "claude-desktop", "grok")

	if err := SetFullContext(true); err != nil {
		t.Fatal(err)
	}
	if settings.Load().DefaultWindow {
		t.Error("Full window left Default window on")
	}
	check("Full window", 872000, 1000000, "codex", "claude")

	if err := SetDefaultWindow(); err != nil {
		t.Fatal(err)
	}
	if err := SetCompactAt(300000); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.FullContext || s.DefaultWindow {
		t.Errorf("Compact at left fullContext %v, defaultWindow %v", s.FullContext, s.DefaultWindow)
	}
	check("Compact at 300K", 272000, 300000, "codex", "claude")
	if err := SetDefaultWindow(); err != nil {
		t.Fatal(err)
	}
	if err := SetFullContext(false); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.FullContext || s.DefaultWindow || s.CompactAt != 300000 {
		t.Errorf("Full window off left fullContext %v, defaultWindow %v, compactAt %d", s.FullContext, s.DefaultWindow, s.CompactAt)
	}

	// one agent's own, under Full window for every agent; Default alone
	// is a whole window
	if err := SetFullContext(true); err != nil {
		t.Fatal(err)
	}
	if err := SetAgentCompact("codex", &settings.AgentCompact{Default: true}); err != nil {
		t.Fatal(err)
	}
	if c := settings.Load().AgentCompacts["codex"]; !c.Full || !c.Default {
		t.Errorf("Codex's own Default window saved as %+v", c)
	}
	check("Codex's own Default window", 272000, 1000000, "codex")
	check("every agent's Full window beside it", 872000, 1000000, "claude")
	if err := SetAgentCompact("codex", &settings.AgentCompact{Full: true}); err != nil {
		t.Fatal(err)
	}
	check("Codex's own Full window", 872000, 1000000, "codex")
}
