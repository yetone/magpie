package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// relayWindowSandbox is a HOME with a relay's DeepSeek V4.1 Flash, 1M
// (1048576, as models.dev lists it), and a 400K GPT, both with efforts as
// a relay lists them.
func relayWindowSandbox(t *testing.T) (home, path string) {
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := provider.Save(provider.Provider{ID: "dq", Name: "蝶祈云", Chat: "http://127.0.0.1:1/v1", Key: "k",
		Models: []string{"deepseek-v4.1-flash", "gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("dq", "http://127.0.0.1:1/v1", []catalog.Model{
		{ID: "deepseek-v4.1-flash", Context: 1048576}, {ID: "gpt-5.5", Context: 400000},
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"dq/deepseek-v4.1-flash", "dq/gpt-5.5"} {
		if err := provider.SetModelEfforts(id, []string{"low", "high", "max"}); err != nil {
			t.Fatal(err)
		}
	}
	path = filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{"theme":"dark"}`)
	return home, path
}

// TestClaudeDesktopOwnWindowRunsWhole (Discord, 12-03, Windows, v0.1.5450):
// Claude Desktop's Code tab read "Context window 178.2K / 272K" on a
// relay's DeepSeek V4.1 Flash, with Claude Desktop's Context window set
// to 1M in magpie. That window was told (CLAUDE_CODE_MAX_CONTEXT_TOKENS
// 1000000), but each model's modelSettings autoCompactWindow stayed
// magpie's working window, 272000, which Claude Code shows as the window:
// desktopPlan asked only whether a window was typed on the provider
// (WindowTyped), never in the agent's own sheet (Entry.WindowSet), though
// Codex's CompactFor did. A window the user set for the agent runs the
// model to it; a model they set none for keeps Long conversations' 272K;
// a Compact at they typed still comes first.
func TestClaudeDesktopOwnWindowRunsWhole(t *testing.T) {
	home, path := relayWindowSandbox(t)
	if err := claudeDesktop(home).Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, e := range provider.Catalog() {
		ids[e.ID] = gateway.DesktopID(e)
	}
	// the window Claude Code runs a model at: its own entry, else the
	// top-level autoCompactWindow, else the window it is told
	runs := func(ref string) string {
		t.Helper()
		if v, ok := edit.GetJSON(path, budgetPath(ids[ref])); ok {
			return v
		}
		if v, ok := edit.GetJSON(path, "autoCompactWindow"); ok {
			return v
		}
		v, _ := edit.GetJSON(path, "env."+claudeContextEnv)
		return v
	}
	sync := func() {
		t.Helper()
		if err := claude(home).Sync(); err != nil {
			t.Fatal(err)
		}
	}
	// Long conversations' default, nothing typed: both at 272K
	if runs("dq/deepseek-v4.1-flash") != "272000" || runs("dq/gpt-5.5") != "272000" {
		t.Fatalf("default: deepseek %q gpt %q: %s", runs("dq/deepseek-v4.1-flash"), runs("dq/gpt-5.5"), readFile(path))
	}
	// Context window 1M for every model, in Claude Desktop's sheet: each
	// runs to the window it is told, the GPT's own 400K under it
	if err := provider.SetAgentContexts("claude-desktop", map[string]int{"*": 1000000}); err != nil {
		t.Fatal(err)
	}
	sync()
	if runs("dq/deepseek-v4.1-flash") != "1000000" || runs("dq/gpt-5.5") != "400000" {
		t.Fatalf("1M for every model: deepseek %q gpt %q: %s", runs("dq/deepseek-v4.1-flash"), runs("dq/gpt-5.5"), readFile(path))
	}
	// 1M for the DeepSeek alone: the GPT keeps the default
	if err := provider.SetAgentContexts("claude-desktop", map[string]int{"dq/deepseek-v4.1-flash": 1000000}); err != nil {
		t.Fatal(err)
	}
	sync()
	if runs("dq/deepseek-v4.1-flash") != "1000000" || runs("dq/gpt-5.5") != "272000" {
		t.Fatalf("1M for the DeepSeek: deepseek %q gpt %q: %s", runs("dq/deepseek-v4.1-flash"), runs("dq/gpt-5.5"), readFile(path))
	}
	// Compact at typed in Long conversations still holds it
	s := settings.Load()
	s.AgentCompacts = map[string]settings.AgentCompact{"claude": {At: 500000}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	sync()
	if runs("dq/deepseek-v4.1-flash") != "500000" {
		t.Fatalf("Compact at 500K typed: deepseek %q: %s", runs("dq/deepseek-v4.1-flash"), readFile(path))
	}
}

// TestClaudeCodeOwnWindowRunsWhole: the same for Claude Code itself, alone
// on magpie on the relay's 400K GPT, with 1M for every model in its own
// sheet: its window, 400K, was told, and CLAUDE_CODE_AUTO_COMPACT_WINDOW
// held it to 272000. The 1M DeepSeek is handed by its [1m] id and runs to
// 1M with nothing else written.
func TestClaudeCodeOwnWindowRunsWhole(t *testing.T) {
	home, path := relayWindowSandbox(t)
	a := claude(home)
	get := func(k string) string { v, _ := edit.GetJSON(path, "env."+k); return v }
	for _, c := range []struct{ main, window, compact string }{
		{"dq/gpt-5.5", "400000", ""},
		{"dq/deepseek-v4.1-flash", "", ""},
	} {
		if err := provider.SetAgentContexts("claude", nil); err != nil {
			t.Fatal(err)
		}
		if err := a.Field("model").Set(c.main); err != nil {
			t.Fatal(err)
		}
		if get(claudeCompactEnv) != "272000" {
			t.Fatalf("%s, default: %s %q: %s", c.main, claudeCompactEnv, get(claudeCompactEnv), readFile(path))
		}
		if err := provider.SetAgentContexts("claude", map[string]int{"*": 1000000}); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if get(claudeCompactEnv) != c.compact || get(claudeContextEnv) != c.window {
			t.Fatalf("%s, 1M in Claude Code's sheet: compact %q window %q: %s", c.main, get(claudeCompactEnv), get(claudeContextEnv), readFile(path))
		}
	}
}
