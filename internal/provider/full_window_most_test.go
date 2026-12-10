package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// Full window tells an agent a model's whole window, and for a model whose
// list says it takes more than the window it is served at — a relay's
// Codex entry of GPT-6.2 Astra, context_window 272K and
// max_context_window 872K — that is the most it takes (Mahiro on Discord:
// with Full window on, 6.2 Astra was still 272K in Codex). Every agent Full
// window speaks to is told it: Codex, Claude Code, Claude Desktop's Code
// tab, Grok Build and Kigi; an agent it doesn't speak to keeps the window.
// A window the user typed for the model, on its provider or for the agent,
// stays theirs; the longest context for every model still holds; an
// agent's own Long conversations without Full window, and Grok Build at
// magpie's default, keep 272K; an agent's "*" reaches the most, not the
// window.
func TestFullWindowTellsTheMostAModelTakes(t *testing.T) {
	isolate(t)
	limitsHome(t)
	const url = "http://127.0.0.1:1/v1"
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: url, Models: []string{"gpt-6.2-astra", "plain"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", url, []catalog.Model{
		{ID: "gpt-6.2-astra", Context: 272000, MaxContext: 872000},
		{ID: "plain", Context: 400000},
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
	check := func(when string, want map[string]int) {
		t.Helper()
		for agent, n := range want {
			if got := window(agent, "relay/gpt-6.2-astra"); got != n {
				t.Errorf("%s: %s is told %d, want %d", when, agent, got, n)
			}
		}
		if got := window("codex", "relay/plain"); got != 400000 {
			t.Errorf("%s: a model with no larger most is told %d, want its 400000", when, got)
		}
	}
	check("Full window off", map[string]int{"codex": 272000, "claude": 272000, "grok": 272000, "pi": 272000})

	if err := SetFullContext(true); err != nil {
		t.Fatal(err)
	}
	check("Full window on", map[string]int{"codex": 872000, "claude": 872000, "claude-desktop": 872000, "grok": 872000, "kigi": 872000,
		"pi": 272000, "opencode": 272000, "dsh": 272000})

	// the longest context for every model still holds
	if err := SetContextCap(500000); err != nil {
		t.Fatal(err)
	}
	check("a 500K cap", map[string]int{"codex": 500000, "claude": 500000})
	if err := SetContextCap(0); err != nil {
		t.Fatal(err)
	}

	// Codex's own Long conversations, Full window off, over every agent's
	if err := SetAgentCompact("codex", &settings.AgentCompact{}); err != nil {
		t.Fatal(err)
	}
	check("Codex's own Long conversations", map[string]int{"codex": 272000, "claude": 872000})
	if err := SetAgentCompact("codex", nil); err != nil {
		t.Fatal(err)
	}

	// a window the user typed for the agent stays theirs, and "*" reaches
	// the most the model takes
	if err := SetAgentContexts("codex", map[string]int{"relay/gpt-6.2-astra": 300000}); err != nil {
		t.Fatal(err)
	}
	check("a window typed for Codex", map[string]int{"codex": 300000, "claude": 872000})
	if err := SetAgentContexts("codex", nil); err != nil {
		t.Fatal(err)
	}
	// and one typed for the model on its provider
	p, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetContext(*p, "gpt-6.2-astra", 320000); err != nil {
		t.Fatal(err)
	}
	check("a window typed on the provider", map[string]int{"codex": 320000, "claude": 320000})

	// Full window off again, Grok Build at magpie's default (the whole
	// window by its own percent) is not the user's Full window
	p, _ = Find("relay")
	if err := SetContext(*p, "gpt-6.2-astra", 0); err != nil {
		t.Fatal(err)
	}
	if err := SetFullContext(false); err != nil {
		t.Fatal(err)
	}
	check("Full window off again", map[string]int{"codex": 272000, "grok": 272000})
	if err := SetAgentContexts("dsh", map[string]int{"*": 1000000}); err != nil {
		t.Fatal(err)
	}
	if got := window("dsh", "relay/gpt-6.2-astra"); got != 872000 {
		t.Errorf(`dsh's "*" at 1M tells %d, want the most the model takes, 872000`, got)
	}
}
