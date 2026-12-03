package usage

import (
	"slices"
	"testing"
	"time"
)

// shisheng00 on X: Fireworks Nexus's auto picks the model, the request
// says auto and the reply names the model that answered, and the Usage
// page's Models list had one auto row whichever model it was. Each model
// a router picked is its own row now, keyed by the router and the model
// (the ID keeps the router: two routers picking one model stay apart, and
// apart from the model asked by its own name), and a router call whose
// reply named no model, or named the router, stays the router's. A model
// asked by its own name and answered under another (a swap, a dated
// name) is still counted under the one asked.
func TestModelsCountARoutersCallsByTheModelItPicked(t *testing.T) {
	resetUsageTest(t)
	at := time.Now().Add(-time.Minute)
	for _, r := range []Record{
		{Provider: "fireworks-nexus", Model: "auto", Served: "accounts/fireworks/models/kimi-k2p6", Input: 100},
		{Provider: "fireworks-nexus", Model: "auto", Served: "accounts/fireworks/models/kimi-k2p6", Input: 50},
		{Provider: "fireworks-nexus", Model: "auto", Served: "accounts/fireworks/models/glm-5", Input: 10},
		{Provider: "fireworks-nexus", Model: "auto", Input: 7},
		{Provider: "fireworks-nexus", Model: "auto", Served: "auto", Input: 3},
		{Provider: "openrouter", Model: "openrouter/auto", Served: "anthropic/claude-sonnet-4.5", Input: 20},
		{Provider: "openrouter", Model: "anthropic/claude-sonnet-4.5", Served: "anthropic/claude-sonnet-4.5", Input: 5},
		{Provider: "friend", Model: "group/fast", Served: "deepseek/deepseek-v4.1-flash", Input: 4},
		{Provider: "openai", Model: "gpt-5", Served: "gpt-5-2025-08-07", Input: 2},
		{Provider: "relay", Model: "claude-opus-4", Served: "claude-sonnet-4", Input: 1},
	} {
		r.Time, r.Agent, r.Status = at, "codex", 200
		Append(r)
	}
	type row struct {
		id, model string
		input     int
	}
	var got []row
	for _, g := range Summarize(All).Models {
		got = append(got, row{g.ID, g.Model, g.Input})
	}
	want := []row{
		{"fireworks-nexus/auto → accounts/fireworks/models/kimi-k2p6", "accounts/fireworks/models/kimi-k2p6", 150},
		{"openrouter/openrouter/auto → anthropic/claude-sonnet-4.5", "anthropic/claude-sonnet-4.5", 20},
		{"fireworks-nexus/auto → accounts/fireworks/models/glm-5", "accounts/fireworks/models/glm-5", 10},
		{"fireworks-nexus/auto", "auto", 10},
		{"openrouter/anthropic/claude-sonnet-4.5", "anthropic/claude-sonnet-4.5", 5},
		{"friend/group/fast → deepseek/deepseek-v4.1-flash", "deepseek/deepseek-v4.1-flash", 4},
		{"openai/gpt-5", "gpt-5", 2},
		{"relay/claude-opus-4", "claude-opus-4", 1},
	}
	sortRows := func(rs []row) {
		slices.SortFunc(rs, func(a, b row) int {
			if a.id < b.id {
				return -1
			}
			if a.id > b.id {
				return 1
			}
			return 0
		})
	}
	sortRows(got)
	sortRows(want)
	if !slices.Equal(got, want) {
		t.Fatalf("models:\n got %+v\nwant %+v", got, want)
	}
}
