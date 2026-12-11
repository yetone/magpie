package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Grandly4604 on X: Kiro's Claude Opus 5.5, whose window Kiro lists as 1M
// (kiro.dev/docs/models), showed 272K in Claude Code. The main model was
// another vendor's, so magpie wrote its working window as
// CLAUDE_CODE_AUTO_COMPACT_WINDOW, which Claude Code takes for every model
// it runs on: Opus 5.5 on the opus tier or picked in /model was held to
// 272K too. A Claude model, by whichever provider, now gets its own window
// under modelSettings beside such a main, as a Claude main runs to its own;
// another vendor's model is held as before.
func TestClaudeModelBesideAnotherMainKeepsItsWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	spec := "@magpie-community/opencode-kiro-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{"kiro": {"type": "api", "key": "k"}})
	// the plugin's list as it makes it from Kiro's ListAvailableModels
	// (tokenLimits.maxInputTokens as the context): Opus 5.5 at Kiro's 1M,
	// and two models of other vendors, one of them 1M
	plugin.UseCached([]plugin.Provider{{ID: "kiro", Spec: spec, Name: "Kiro",
		Models: []plugin.Model{
			{ID: "claude-opus-5.5", Name: "Claude Opus 5.5", Context: 1000000, Output: 128000},
			{ID: "glm-5", Name: "glm-5", Context: 200000, Output: 32000},
			{ID: "deepseek-4", Name: "deepseek-4", Context: 1000000, Output: 32000},
		},
		Accounts: []plugin.Account{{Key: "kiro", Type: "api"}}}})
	t.Cleanup(plugin.Settle)
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, `{}`)
	a := claude(home)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	get := func(k string) string { v, _ := edit.GetJSON(path, k); return v }
	opus := func() string { return get(`modelSettings.kiro/claude-opus-5-5.autoCompactWindow`) }
	other := func() string { return get(`modelSettings.kiro/deepseek-4.autoCompactWindow`) }
	check := func(what, compact, top, opusWant string) {
		t.Helper()
		if got := get("env." + claudeCompactEnv); got != compact {
			t.Fatalf("%s: %s %q, want %q\n%s", what, claudeCompactEnv, got, compact, readFile(path))
		}
		if got := get("autoCompactWindow"); got != top {
			t.Fatalf("%s: autoCompactWindow %q, want %q\n%s", what, got, top, readFile(path))
		}
		if got := opus(); got != opusWant {
			t.Fatalf("%s: Opus 5.5's window %q, want %q\n%s", what, got, opusWant, readFile(path))
		}
		// another vendor's 1M model is held to the working window, as it
		// was: by the top-level window, with no entry of its own
		if other() != "" {
			t.Fatalf("%s: another vendor's 1M model got its own window %q\n%s", what, other(), readFile(path))
		}
	}

	// Opus 5.5 is in /model beside a GLM main
	must(a.Field("model").Set("kiro/glm-5"))
	if m := get("model"); m != "kiro/glm-5" {
		t.Fatalf("model %q", m)
	}
	check("in /model", "", "272000", "1000000")
	// the GLM main runs as before: told its own 200K, held to 272K at most
	if w := get("env." + claudeContextEnv); w != "200000" {
		t.Fatalf("the GLM main's window: %q\n%s", w, readFile(path))
	}
	// and on the opus tier, as the reporter's
	must(a.Field("opus").Set("kiro/claude-opus-5.5"))
	if o := get("env.ANTHROPIC_DEFAULT_OPUS_MODEL"); o != "kiro/claude-opus-5-5[1m]" {
		t.Fatalf("opus tier %q", o)
	}
	must(a.Sync())
	check("on the opus tier", "", "272000", "1000000")
	// a 1M main of another vendor's: held to the working window, Opus not
	must(a.Field("model").Set("kiro/deepseek-4"))
	check("beside a 1M DeepSeek", "", "272000", "1000000")
	// and with a smaller haiku tier, where each model already had its own
	// window (claudeLongMain): Opus was left to the top-level 272K there
	must(a.Field("haiku").Set("kiro/glm-5"))
	check("beside a 1M DeepSeek and a GLM haiku", "", "272000", "1000000")
	must(a.Field("haiku").Set(""))

	// Opus 5.5 as the main: as before, nothing holds it, and what magpie
	// wrote for it beside another main is gone
	must(a.Field("model").Set("kiro/claude-opus-5.5"))
	if c := get("env." + claudeCompactEnv); c != "" {
		t.Fatalf("a Claude main: %q", c)
	}
	if top := get("autoCompactWindow"); top != "" {
		t.Fatalf("a Claude main: autoCompactWindow %q", top)
	}
	if o := opus(); o != "" {
		t.Fatalf("a Claude main kept magpie's entry for it: %q", o)
	}

	// Full window: nothing is held, and nothing is written for Opus
	must(settings.Save(settings.Settings{FullContext: true}))
	must(a.Field("model").Set("kiro/glm-5"))
	if c, top, o := get("env."+claudeCompactEnv), get("autoCompactWindow"), opus(); c != "" || top != "" || o != "" {
		t.Fatalf("full window: %q %q %q\n%s", c, top, o, readFile(path))
	}
	must(settings.Save(settings.Settings{}))
	must(a.Sync())
	check("back from full window", "", "272000", "1000000")

	// a threshold typed for the main model is the user's, held as before
	// by the variable (#876)
	must(provider.SetModelCompacts("kiro", map[string]int{"glm-5": 150000}))
	must(a.Sync())
	if c, o := get("env."+claudeCompactEnv), opus(); c != "150000" || o != "" {
		t.Fatalf("a threshold typed for the main: env %q, Opus %q\n%s", c, o, readFile(path))
	}
	must(provider.SetModelCompacts("kiro", nil))
	must(a.Sync())
	check("threshold gone", "", "272000", "1000000")

	// the user's own autoCompactWindow is theirs, Opus 5.5 included
	must(a.Field("model").Set("kiro/claude-opus-5.5"))
	must(edit.SetJSON(path, edit.KV{Path: "autoCompactWindow", Value: 400000}))
	must(a.Field("model").Set("kiro/glm-5"))
	must(a.Sync())
	if top, o, c := get("autoCompactWindow"), opus(), get("env."+claudeCompactEnv); top != "400000" || o != "" || c != "" {
		t.Fatalf("the user's own window: top %q, Opus %q, env %q\n%s", top, o, c, readFile(path))
	}
}

// claudeHeld is the window magpie holds Claude Code's main model to when it
// isn't one of Claude's own: CLAUDE_CODE_AUTO_COMPACT_WINDOW, or the
// top-level autoCompactWindow while a Claude model is on a tier or in
// /model beside it (claudeBeside), which the variable would hold too
// claudeRunsAt is the auto-compact window Claude Code takes for the model
// it is handed as id from the settings at path, as 2.1.332's QS() reads
// it: CLAUDE_CODE_AUTO_COMPACT_WINDOW, else id's modelSettings entry
// (lowercased, "[1m]" dropped), else the top-level autoCompactWindow;
// whichever layout magpie wrote, the variable alone or a plan.
func claudeRunsAt(path, id string) string {
	if v, _ := edit.GetJSON(path, "env."+claudeCompactEnv); v != "" {
		return v
	}
	raw, _ := edit.GetJSON(path, "modelSettings")
	for k, v := range budgetsRead(raw) {
		if budgetKey(k) == budgetKey(id) {
			return v
		}
	}
	v, _ := edit.GetJSON(path, "autoCompactWindow")
	return v
}

func claudeHeld(path string) string {
	if v, _ := edit.GetJSON(path, "env."+claudeCompactEnv); v != "" {
		return v
	}
	v, _ := edit.GetJSON(path, "autoCompactWindow")
	return v
}
