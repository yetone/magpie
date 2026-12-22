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
// model to it; a model they set none for keeps Long conversations' 272K,
// unless Desktop shows it by its 1M entry (the 1M DeepSeek,
// TestClaudeDesktop1MEntryRunsTo1M); a Compact at they typed still comes
// first.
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
	// Long conversations' default, nothing typed: the GPT at 272K, the
	// 1M DeepSeek, shown by its 1M entry, at the whole window told
	if runs("dq/deepseek-v4.1-flash") != "1048576" || runs("dq/gpt-5.5") != "272000" {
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
	// the DeepSeek is told the largest beside the GPT, which /model
	// offers below it, and each runs to its own there (#4509)
	for _, c := range []struct{ main, window, compact, gpt string }{
		{"dq/gpt-5.5", "400000", "", ""},
		{"dq/deepseek-v4.1-flash", "1000000", "1000000", "400000"},
	} {
		if err := provider.SetAgentContexts("claude", nil); err != nil {
			t.Fatal(err)
		}
		if err := a.Field("model").Set(c.main); err != nil {
			t.Fatal(err)
		}
		// beside the GPT the DeepSeek is held to the working window by a
		// plan of each model's own (#4509), as by the variable alone
		if v := claudeRunsAt(path, c.main); v != "272000" {
			t.Fatalf("%s, default: compacts at %q: %s", c.main, v, readFile(path))
		}
		if err := provider.SetAgentContexts("claude", map[string]int{"*": 1000000}); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		compact := get(claudeCompactEnv)
		if c.compact != "" {
			compact = claudeRunsAt(path, c.main)
		}
		if compact != c.compact || get(claudeContextEnv) != c.window || c.gpt != "" && claudeRunsAt(path, "dq/gpt-5.5") != c.gpt {
			t.Fatalf("%s, 1M in Claude Code's sheet: compact %q window %q: %s", c.main, compact, get(claudeContextEnv), readFile(path))
		}
	}
}

// TestClaudeOrphanedWindowsReclaimed (Discord, 12-03): Claude Desktop's
// Code tab held a relay's 1M DeepSeek to 272K, and nothing set in magpie
// moved it. ~/.claude/settings.json's env had CLAUDE_CODE_AUTO_COMPACT_WINDOW
// 272000 and CLAUDE_CODE_MAX_CONTEXT_TOKENS 4000, both magpie's, with no
// record of them in its stash, so each read as the user's own: the first
// took precedence over every model's window, and kept writeWindow off the
// plan that gives each its own, and the second, the least window of every
// model Desktop lists (a 4K OCR model's), held Claude Code to 4K on a
// model it doesn't know. The least window leaves out a model too small
// for Claude Code, and a value of magpie's own whose record was lost is
// magpie's again; the user's own values stay theirs.
func TestClaudeOrphanedWindowsReclaimed(t *testing.T) {
	home, path := relayWindowSandbox(t)
	if err := provider.Save(provider.Provider{ID: "ocr", Name: "OCR", Chat: "http://127.0.0.1:2/v1", Key: "k",
		Models: []string{"deepseek-ocr"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("ocr", "http://127.0.0.1:2/v1", []catalog.Model{{ID: "deepseek-ocr", Context: 4000}}); err != nil {
		t.Fatal(err)
	}
	a := claude(home)
	if err := claudeDesktop(home).Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set("dq/gpt-5.5"); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, e := range provider.Catalog() {
		ids[e.ID] = gateway.DesktopID(e)
	}
	get := func(k string) string { v, _ := edit.GetJSON(path, "env."+k); return v }
	put := func(k, v string) {
		t.Helper()
		if err := edit.SetJSON(path, edit.KV{Path: "env." + k, Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	sync := func() {
		t.Helper()
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	lost := func() { forget("claude.compact_window", "claude.compact_long", "claude.context_tokens") }

	// the user's own auto-compact window keeps magpie to one window for
	// every model: the least that Claude Code can run in, not the OCR
	// model's 4K
	put(claudeCompactEnv, "500000")
	sync()
	if get(claudeCompactEnv) != "500000" || get(claudeContextEnv) != "400000" {
		t.Fatalf("the user's 500000: compact %q window %q: %s", get(claudeCompactEnv), get(claudeContextEnv), readFile(path))
	}

	// magpie's 272000 and 4000, their records lost: magpie's again, so
	// a 1M window set for Desktop runs the DeepSeek to it
	put(claudeCompactEnv, "272000")
	put(claudeContextEnv, "4000")
	lost()
	if err := provider.SetAgentContexts("claude-desktop", map[string]int{"*": 1000000}); err != nil {
		t.Fatal(err)
	}
	sync()
	if get(claudeCompactEnv) != "" || get(claudeContextEnv) == "4000" {
		t.Fatalf("lost records: compact %q window %q: %s", get(claudeCompactEnv), get(claudeContextEnv), readFile(path))
	}
	if v, _ := edit.GetJSON(path, budgetPath(ids["dq/deepseek-v4.1-flash"])); v != "1000000" {
		t.Fatalf("the DeepSeek runs at %q: %s", v, readFile(path))
	}

	// magpie's 272000 with its record lost goes with Claude Code off
	// magpie
	if err := provider.SetAgentContexts("claude-desktop", nil); err != nil {
		t.Fatal(err)
	}
	if err := claudeDesktop(home).Field("provider").Set(""); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set("dq/gpt-5.5"); err != nil {
		t.Fatal(err)
	}
	if get(claudeCompactEnv) != "272000" {
		t.Fatalf("on the GPT: compact %q: %s", get(claudeCompactEnv), readFile(path))
	}
	forget("claude.compact_window", "claude.compact_long")
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if get(claudeCompactEnv) != "" {
		t.Fatalf("off magpie, magpie's lost 272000 stayed: %s", readFile(path))
	}

	// values only the user writes stay theirs, record or none
	if err := a.Field("model").Set("dq/gpt-5.5"); err != nil {
		t.Fatal(err)
	}
	if err := claudeDesktop(home).Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	put(claudeCompactEnv, "300000")
	put(claudeContextEnv, "64000")
	lost()
	sync()
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if get(claudeCompactEnv) != "300000" || get(claudeContextEnv) != "64000" {
		t.Fatalf("the user's own: compact %q window %q: %s", get(claudeCompactEnv), get(claudeContextEnv), readFile(path))
	}
}

// TestClaudeOrphanedCompactReclaimedInWSL: the same lost 272000 in Claude
// Code's own settings.json, here and in a WSL distro's, kept Full window
// in magpie from reaching it; once magpie's again, it goes.
func TestClaudeOrphanedCompactReclaimedInWSL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	d := distro{Name: "Ubuntu", Home: "/home/me", Root: t.TempDir(), Running: true, Mirrored: true}
	for _, c := range []struct {
		name   string
		at     place
		prefix string
	}{
		{"native", here(home), "claude"},
		{"wsl", d.place("claude@wsl:Ubuntu"), "claude@wsl:Ubuntu"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := settings.Save(settings.Settings{}); err != nil {
				t.Fatal(err)
			}
			if err := provider.Save(provider.Provider{ID: "dq", Name: "DQ", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"gpt-5.5"}}); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive("dq", "http://127.0.0.1:1/v1", []catalog.Model{{ID: "gpt-5.5", Context: 400000}}); err != nil {
				t.Fatal(err)
			}
			a := claudeIn(c.at)
			path := filepath.Join(c.at.claudeDir(), "settings.json")
			writeFile(t, path, `{"theme":"dark"}`)
			if err := a.Apply("model", "dq/gpt-5.5"); err != nil {
				t.Fatal(err)
			}
			get := func() string { v, _ := edit.GetJSON(path, "env."+claudeCompactEnv); return v }
			if get() != "272000" {
				t.Fatalf("on magpie: %q: %s", get(), readFile(path))
			}
			forget(c.prefix+".compact_window", c.prefix+".compact_long")
			s := settings.Load()
			s.FullContext = true
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			if get() != "" {
				t.Fatalf("Full window, magpie's lost 272000: %q: %s", get(), readFile(path))
			}
		})
	}
}
