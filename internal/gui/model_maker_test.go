package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A provider's models say their maker, so its editor draws them by maker
// (WJaunita45604 on X): known by the id, a relay's vendor/ prefix taken
// off, else by the name (Bedrock's us.anthropic. ids); none for a model of
// a maker magpie doesn't know.
func TestProviderModelsSayTheirMaker(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "sk-aaaa1111"}
	if err := catalog.SaveLive("relay", "https://relay.example/v1", []catalog.Model{
		{ID: "gpt-6.1"},
		{ID: "claude-opus-5-5"},
		{ID: "us.anthropic.claude-sonnet-4-5-20250929-v1:0", Name: "Claude Sonnet 4.5"},
		{ID: "global.zai.glm-5.4", Name: "global.zai.glm-5.4"},
		{ID: "deepseek/deepseek-v4.1"},
		{ID: "Qwen3.8-Max"},
		{ID: "glm-plan", Name: "GLM-5.3"},
		{ID: "llama-4-maverick"},
		// two releases under Qoder's opaque ids, apart by their names (#11059)
		{ID: "mode-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "Deepseek-V4.1-Flash-1214"},
		{ID: "mode-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "Deepseek-V4.1-Flash-1017"},
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"mode-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": "deepseek-color", "mode-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb": "deepseek-color",
		"gpt-6.1": "openai", "claude-opus-5-5": "claude-color", "us.anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-color",
		"global.zai.glm-5.4":     "zhipu-color",
		"deepseek/deepseek-v4.1": "deepseek-color", "Qwen3.8-Max": "qwen-color", "glm-plan": "zhipu-color", "llama-4-maverick": "",
	}
	got := map[string]string{}
	for _, m := range providerInfo(p, nil).Models {
		got[m.ID] = m.Maker
	}
	for id, maker := range want {
		if g, ok := got[id]; !ok || g != maker {
			t.Errorf("%s: maker %q (listed %v), want %q", id, g, ok, maker)
		}
	}
}

// Amazon Bedrock's built-in models are under their makers and by their
// names, as one added by hand beside them is, and a name the user gave one
// is kept: Claude Fable 5.2 was global.anthropic.claude-fable-5-2 under
// Other, renamed or not (#11164, hohopat1 on X). Both in the provider's
// editor and in an agent's list.
func TestBedrockModelsSayTheirMakerAndName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	// as models.dev has them
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"amazon-bedrock":{"id":"amazon-bedrock","models":{
	  "global.anthropic.claude-fable-5-2":{"id":"global.anthropic.claude-fable-5-2","name":"Claude Fable 5.2 (Global)"},
	  "global.anthropic.claude-opus-5-5":{"id":"global.anthropic.claude-opus-5-5","name":"Claude Opus 5.5 (Global)"},
	  "global.anthropic.claude-opus-9":{"id":"global.anthropic.claude-opus-9","name":"Claude Opus 9 (Global)"},
	  "deepseek.v3.2":{"id":"deepseek.v3.2","name":"DeepSeek-V3.2"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	p, err := provider.FromPreset("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	p.Key = "k"
	// one added by hand, not in the preset
	p.Models = append(slices.Clone(provider.Preset("bedrock").Models), "global.anthropic.claude-opus-9")
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName("bedrock/global.anthropic.claude-opus-5-5", "My Opus"); err != nil {
		t.Fatal(err)
	}
	saved, err := provider.Find("bedrock")
	if err != nil {
		t.Fatal(err)
	}
	editor := map[string]modelJSON{}
	for _, m := range providerInfo(*saved, nil).Models {
		editor[m.ID] = m
		if m.Maker == "" {
			t.Errorf("the editor's %s has no maker", m.ID)
		}
	}
	a, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]agentModelJSON{}
	for _, m := range agentModelList(a) {
		if id, ok := strings.CutPrefix(m.ID, "bedrock/"); ok {
			listed[id] = m
		}
	}
	for _, w := range []struct{ id, name, maker string }{
		{"global.anthropic.claude-fable-5-2", "Claude Fable 5.2 (Global)", "claude-color"},
		{"global.anthropic.claude-opus-9", "Claude Opus 9 (Global)", "claude-color"},
		{"deepseek.v3.2", "DeepSeek-V3.2", "deepseek-color"},
		{"global.anthropic.claude-opus-5-5", "My Opus", "claude-color"},
	} {
		if m := editor[w.id]; m.Name != w.name || m.Maker != w.maker {
			t.Errorf("the editor's %s: %q under %q, want %q under %q", w.id, m.Name, m.Maker, w.name, w.maker)
		}
		if m := listed[w.id]; m.Name != w.name || m.Maker != w.maker {
			t.Errorf("Claude Code's %s: %q under %q, want %q under %q", w.id, m.Name, m.Maker, w.name, w.maker)
		}
	}
	// what the renamed one goes back to
	if m := editor["global.anthropic.claude-opus-5-5"]; m.Default != "Claude Opus 5.5 (Global)" {
		t.Errorf("Opus 5.5's own name is %q", m.Default)
	}
}

// An agent's model list says each model's maker as a provider's editor
// does (modelMaker), so grouped by maker (elis_pina on X) a model stands
// under the same maker in both: Bedrock's us.anthropic. id by its name
// under Anthropic, not under Other.
func TestAgentModelsSayTheirMaker(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ids := []string{"gpt-6.1", "us.anthropic.claude-sonnet-4-5-20250929-v1:0", "glm-plan", "llama-4-maverick"}
	if err := catalog.SaveLive("relay", "https://relay.example/v1", []catalog.Model{
		{ID: ids[0]}, {ID: ids[1], Name: "Claude Sonnet 4.5"}, {ID: ids[2], Name: "GLM-5.3"}, {ID: ids[3]},
	}); err != nil {
		t.Fatal(err)
	}
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "sk-aaaa1111", Models: ids}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	editor := map[string]string{}
	for _, m := range providerInfo(p, nil).Models {
		editor["relay/"+m.ID] = m.Maker
	}
	a, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range agentModelList(a) {
		got[m.ID] = m.Maker
	}
	want := map[string]string{"relay/gpt-6.1": "openai", "relay/" + ids[1]: "claude-color", "relay/glm-plan": "zhipu-color", "relay/llama-4-maverick": ""}
	for id, maker := range want {
		if g, ok := got[id]; !ok || g != maker || editor[id] != maker {
			t.Errorf("%s: the list's maker %q (listed %v), the editor's %q, want %q", id, g, ok, editor[id], maker)
		}
	}
}

// By maker, a server of the user's own keeps its models under its name
// (maohy915 on X: 最好ollama的也单独列出来): an Ollama's and another
// magpie's models say so (server), a relay's don't, so a local qwen3 is
// not drawn among Qwen's cloud models, nor another magpie's routing
// group under Other.
func TestAgentModelsSayTheirServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "sk-aaaa1111", Models: []string{"qwen3-max"}},
		{ID: "ollama", Name: "Ollama", Preset: "ollama", Chat: "http://localhost:11434/v1", Models: []string{"qwen3:8b"}},
		{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: "http://192.168.1.20:3425/v1", Key: "secret", Models: []string{"group/fast"}},
	} {
		if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: p.Models[0]}}); err != nil {
			t.Fatal(err)
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	a, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, m := range agentModelList(a) {
		got[m.ID] = m.Server
	}
	want := map[string]bool{"relay/qwen3-max": false, "ollama/qwen3:8b": true, "office/group/fast": true}
	for id, server := range want {
		if g, ok := got[id]; !ok || g != server {
			t.Errorf("%s: server %v (listed %v), want %v; the list: %v", id, g, ok, server, got)
		}
	}
}

// A Remote magpie's routing groups say so (route), as its list did
// (magpie_by "routing group"), in an agent's list and the provider's
// editor, with no maker, so neither draws them among the makers (maohy915
// on X: 我添加远程 magpie，路由组是混在各模型厂家里的哇): one named like a
// model ("Claude Opus pool") went under Anthropic, the rest under Other.
// That magpie's models aren't groups, whatever their id, nor is a relay's
// model whose list says the same: only another magpie's list is believed.
func TestRemoteGroupsSayTheyAreGroups(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	office := provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: "http://192.168.1.20:3425/v1", Key: "secret",
		Models: []string{"group/claude-pool", "group/fast", "relaya/claude-opus-5-5", "relaya/group/x"}}
	relay := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "sk-aaaa1111", Models: []string{"claude-opus-5-5"}}
	lists := map[string][]catalog.Model{
		"office": {
			{ID: "group/claude-pool", Name: "Claude Opus pool", By: catalog.ByGroup},
			{ID: "group/fast", Name: "Fast", By: catalog.ByGroup},
			{ID: "relaya/claude-opus-5-5", Name: "Claude Opus 5.5", By: "RelayA"},
			// an id like a group's, its list says a provider serves it
			{ID: "relaya/group/x", Name: "x", By: "RelayA"},
		},
		"relay": {{ID: "claude-opus-5-5", By: catalog.ByGroup}},
	}
	for _, p := range []provider.Provider{office, relay} {
		if err := catalog.SaveLive(p.ID, p.Chat, lists[p.ID]); err != nil {
			t.Fatal(err)
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]bool{"office/group/claude-pool": true, "office/group/fast": true, "office/relaya/claude-opus-5-5": false, "office/relaya/group/x": false, "relay/claude-opus-5-5": false}
	a, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]agentModelJSON{}
	for _, m := range agentModelList(a) {
		listed[m.ID] = m
	}
	editor := map[string]modelJSON{}
	for _, p := range []provider.Provider{office, relay} {
		for _, m := range providerInfo(p, nil).Models {
			editor[p.ID+"/"+m.ID] = m
		}
	}
	for id, route := range want {
		m, ok := listed[id]
		e, inEditor := editor[id]
		if !ok || !inEditor {
			t.Errorf("%s: listed %v, in the editor %v", id, ok, inEditor)
			continue
		}
		if m.Route != route || e.Route != route {
			t.Errorf("%s: route %v in the list, %v in the editor, want %v", id, m.Route, e.Route, route)
		}
		if route && (m.Maker != "" || m.Logo != "" || e.Maker != "") {
			t.Errorf("%s: a group with a maker: %q, logo %q, the editor's %q", id, m.Maker, m.Logo, e.Maker)
		}
		// still the Remote's model: its visibility and order go by it
		if route && (m.Group != "Office" || !m.Server) {
			t.Errorf("%s: group %q, server %v, want Office's", id, m.Group, m.Server)
		}
	}
	if m := listed["office/relaya/claude-opus-5-5"]; m.Maker != "claude-color" {
		t.Errorf("the Remote's model lost its maker: %q", m.Maker)
	}
}

// A model a server on one of the user's computers runs says so in the
// agents' list (local): the user's own Ollama's, and a Remote magpie's
// Ollama's, as its list said (magpie_local), with that server's name and
// logo there (runBy, runIcon), which the list draws as a group of their
// own; the editor marks the Remote's too. Its other models, its routing
// groups and a relay's say nothing (maohy915 on X: 远程magpie中Ollama的
// 还没有单独列出).
func TestRemoteLocalModelsSayTheirServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	office := provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: "http://192.168.1.20:3425/v1", Key: "secret",
		Models: []string{"ollama/qwen3:8b", "relaya/claude-opus-5-5", "group/fast"}}
	ollama := provider.Provider{ID: "ollama", Name: "Ollama", Preset: "ollama", Icon: "ollama", Chat: "http://127.0.0.1:11434/v1", Models: []string{"llama3.3"}}
	relay := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "sk-aaaa1111", Models: []string{"qwen3:8b"}}
	lists := map[string][]catalog.Model{
		"office": {
			{ID: "ollama/qwen3:8b", Name: "qwen3:8b", By: "Ollama", Local: "ollama"},
			{ID: "relaya/claude-opus-5-5", Name: "Claude Opus 5.5", By: "RelayA"},
			// a group's word is that it is a group
			{ID: "group/fast", Name: "Fast", By: catalog.ByGroup, Local: "ollama"},
		},
		"ollama": {{ID: "llama3.3"}},
		// a list not from a magpie: its word isn't taken
		"relay": {{ID: "qwen3:8b", By: "Ollama", Local: "ollama"}},
	}
	for _, p := range []provider.Provider{office, ollama, relay} {
		if err := catalog.SaveLive(p.ID, p.Chat, lists[p.ID]); err != nil {
			t.Fatal(err)
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	a, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]agentModelJSON{}
	for _, m := range agentModelList(a) {
		listed[m.ID] = m
	}
	type want struct {
		local         bool
		runBy, runIcn string
	}
	for id, w := range map[string]want{
		"ollama/llama3.3":               {true, "", ""},
		"office/ollama/qwen3:8b":        {true, "Ollama", "ollama"},
		"office/relaya/claude-opus-5-5": {},
		"office/group/fast":             {},
		"relay/qwen3:8b":                {},
	} {
		m, ok := listed[id]
		if !ok {
			t.Errorf("%s not listed", id)
			continue
		}
		if m.Local != w.local || m.RunBy != w.runBy || m.RunIcon != w.runIcn {
			t.Errorf("%s: local %v, runBy %q, runIcon %q; want %+v", id, m.Local, m.RunBy, m.RunIcon, w)
		}
	}
	// still the Remote's model: its visibility and order go by it
	if m := listed["office/ollama/qwen3:8b"]; m.Group != "Office" || !m.Server || m.Maker != "qwen-color" {
		t.Errorf("the Remote's Ollama model: group %q, server %v, maker %q", m.Group, m.Server, m.Maker)
	}
	editor := map[string]modelJSON{}
	for _, m := range providerInfo(office, nil).Models {
		editor[m.ID] = m
	}
	if e := editor["ollama/qwen3:8b"]; !e.Local || e.By != "Ollama" {
		t.Errorf("the editor's Ollama model: local %v, by %q", e.Local, e.By)
	}
	for _, id := range []string{"relaya/claude-opus-5-5", "group/fast"} {
		if editor[id].Local {
			t.Errorf("the editor marks %s local", id)
		}
	}
}
