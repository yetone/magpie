package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The real plugin's API metadata says Messages even for its Gemini models
// (#7164), but its ACP session cannot accept stateless cache-warm replays.
func piStatefulCacheHome(t *testing.T, collision bool) (string, string) {
	t.Helper()
	home := syncHome(t)
	if collision {
		if err := provider.Save(provider.Provider{ID: "agy-cli", Name: "Own HTTP provider", Key: "k", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}}); err != nil {
			t.Fatal(err)
		}
	}
	background := plugin.ListInBackground(false)
	t.Cleanup(func() {
		plugin.Settle()
		plugin.ListInBackground(background)
	})
	const spec = "@magpie-community/opencode-agy-cli-auth@0.1.96"
	writeFile(t, filepath.Join(settings.Dir(), "plugins.json"), `{"plugins":[{"spec":"`+spec+`"}]}`)
	writeFile(t, plugin.AuthPath(), `{"agy-cli":{"type":"api","key":"fixture-only"}}`)
	plugin.UseCached([]plugin.Provider{{ID: "agy-cli", Spec: spec, Name: "Antigravity (local agy CLI)",
		Models: []plugin.Model{
			{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", NPM: "@ai-sdk/anthropic"},
			{ID: "gemini-4-carbon", Name: "Gemini 4 Carbon", NPM: "@ai-sdk/anthropic"},
			{ID: "gpt-6-sol", Name: "GPT 6 Sol", NPM: "@ai-sdk/openai"},
		}}})
	id := "agy-cli"
	if collision {
		id = "agy-cli-plugin"
	}
	if err := provider.Save(provider.Provider{ID: "http", Name: "Stateless Claude", Key: "k", Anthropic: "http://127.0.0.1:2", Models: []string{"claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []provider.Group{
		{ID: "gemini-only", Name: "Gemini only", Members: []string{id + "/gemini-4-carbon"}},
		{ID: "claude-mixed", Name: "Mixed Claude", Members: []string{"http/claude-opus-5-5", id + "/claude-opus-5-5"}},
		{ID: "gpt-mixed", Name: "Mixed GPT", Members: []string{"http/claude-opus-5-5", id + "/gpt-6-sol"}},
		{ID: "nested", Name: "Nested mixed", Members: []string{"http/claude-opus-5-5", "group/gemini-only"}},
		{ID: "safe", Name: "Stateless Claude", Members: []string{"http/claude-opus-5-5"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	return home, id
}

func piCacheEntries(t *testing.T, home string) map[string]map[string]any {
	t.Helper()
	p := providerAt(t, filepath.Join(home, ".pi", "agent", "models.json"), "providers")
	out := map[string]map[string]any{}
	for _, raw := range p["models"].([]any) {
		m := raw.(map[string]any)
		out[m["id"].(string)] = m
	}
	return out
}

// The native writer and normal resync both remove the stale warming
// advertisement while keeping the route's API and stateless Claude TTLs.
func TestPiStatefulRoutesHaveNoPromptCache(t *testing.T) {
	home, id := piStatefulCacheHome(t, false)
	a := pi(home)
	if err := a.Field("model").Set("magpie/" + id + "/claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	unsafe := []string{id + "/claude-opus-5-5", id + "/gemini-4-carbon", id + "/gpt-6-sol", "group/gemini-only", "group/claude-mixed", "group/gpt-mixed", "group/nested"}
	check := func() {
		t.Helper()
		entries := piCacheEntries(t, home)
		for _, ref := range unsafe {
			e, ok := entries[ref]
			if !ok {
				t.Fatalf("model %s missing from written models.json", ref)
			}
			if c, set := e["promptCache"]; set {
				t.Errorf("stateful route %s advertises cache-warm replay: %v", ref, c)
			}
		}
		if got := entries[id+"/claude-opus-5-5"]["api"]; got != "anthropic-messages" {
			t.Errorf("stateful bridge lost its request API: %v", got)
		}
		for ref, long := range map[string]bool{"http/claude-opus-5-5": true, "group/safe": false} {
			cache, ok := entries[ref]["promptCache"].(map[string]any)
			if !ok || cache["short"] != float64(300) || long && cache["long"] != float64(3600) || !long && cache["long"] != nil {
				t.Errorf("stateless route %s lost its supported cache tiers: %v", ref, cache)
			}
		}
	}
	check()
	path := filepath.Join(home, ".pi", "agent", "models.json")
	p := providerAt(t, path, "providers")
	for _, raw := range p["models"].([]any) {
		e := raw.(map[string]any)
		if e["id"] != "http/claude-opus-5-5" && e["id"] != "group/safe" {
			e["promptCache"] = map[string]any{"short": 300, "long": 3600}
		}
	}
	b, err := json.Marshal(map[string]any{"providers": map[string]any{"magpie": p}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(b))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check()
	// A group already advertised as safe loses the advertisement as soon
	// as a stateful route joins, and gets its TTL back after it leaves.
	if err := provider.SaveGroup(provider.Group{ID: "safe", Name: "Stateless Claude", Members: []string{"http/claude-opus-5-5", id + "/gemini-4-carbon"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if e := piCacheEntries(t, home)["group/safe"]; e["promptCache"] != nil {
		t.Errorf("group still advertises warm replays after a stateful member joined: %v", e)
	}
	if err := provider.SaveGroup(provider.Group{ID: "safe", Name: "Stateless Claude", Members: []string{"http/claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestPiPromptCacheUsesPluginIdentity(t *testing.T) {
	home, id := piStatefulCacheHome(t, true)
	a := pi(home)
	if err := a.Field("model").Set("magpie/" + id + "/claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	entries := piCacheEntries(t, home)
	if e, ok := entries["agy-cli-plugin/claude-opus-5-5"]; !ok || e["promptCache"] != nil {
		t.Errorf("renamed stateful plugin advertises warming: %v", e)
	}
	if e, ok := entries["agy-cli/claude-opus-5-5"]; !ok || e["promptCache"] == nil {
		t.Errorf("the user's HTTP provider lost caching because of its name: %v", e)
	}
	for _, ref := range []string{"group/gemini-only", "group/claude-mixed", "group/nested"} {
		if e, ok := entries[ref]; !ok || e["promptCache"] != nil {
			t.Errorf("group with a renamed stateful plugin advertises warming: %s: %v", ref, e)
		}
	}
}

func TestPiStatefulPromptCacheOnForcedProtocols(t *testing.T) {
	for _, api := range []string{"anthropic-messages", "openai-completions", "openai-responses"} {
		t.Run(api, func(t *testing.T) {
			home, id := piStatefulCacheHome(t, false)
			a := pi(home)
			if err := a.Field("model").Set("magpie/" + id + "/claude-opus-5-5"); err != nil {
				t.Fatal(err)
			}
			if err := a.Field("protocol").Set(api); err != nil {
				t.Fatal(err)
			}
			for _, ref := range []string{id + "/claude-opus-5-5", id + "/gpt-6-sol", "group/claude-mixed", "group/gpt-mixed"} {
				e, ok := piCacheEntries(t, home)[ref]
				if !ok || e["promptCache"] != nil {
					t.Errorf("%s on %s still advertises stateful warm replay: %v", ref, api, e)
				}
			}
		})
	}
}
