package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// desktopCodeHere puts a Claude Code that Claude Desktop fetched for its
// Code tab in its own mode, on the user's Anthropic sign-in
// (desktopdir.ClaudeCodeOwn), in home; the func takes it out again.
func desktopCodeHere(t *testing.T, home string) func() {
	t.Helper()
	bin := "claude"
	if desktopdir.OS == "windows" {
		bin = "claude.exe"
	}
	dir := filepath.Join(desktopdir.Sets(desktopdir.OS, home, os.Getenv)[0].Data, "claude-code")
	if err := os.MkdirAll(filepath.Join(dir, "2.1.316"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2.1.316", bin), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if !desktopCodeOwn(home) {
		t.Fatal("no Code tab of Desktop's own in the sandbox")
	}
	return func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
}

// claudeAliasHome is a sandbox HOME with an Anthropic key and DeepSeek in
// magpie, and an empty settings.json for Claude Code.
func claudeAliasHome(t *testing.T) (home, path string) {
	t.Helper()
	home = syncHome(t)
	for _, p := range []provider.Provider{
		{ID: "anth", Name: "Anthropic", Chat: "https://api.anthropic.com/v1", Key: "k", Models: []string{"claude-opus-4-7", "claude-sonnet-4-6", "claude-haiku-4-5"}},
		{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	path = filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return home, path
}

// TestClaudeMainModelIsItsID (#8378): settings.json's "model" is what
// Claude Code, /model and every app that starts the local claude (T3
// Code, Orca, claude-agent-acp) read as the model it runs, and an alias
// there ("sonnet[1m]") took the model's own row out of their lists. With
// no Code tab of Claude Desktop's own to read it, the model is written as
// its id. The alias an older magpie wrote goes back to the id at the next
// Sync, for every user; a model the user set, a tier row they picked
// among them, stays theirs.
func TestClaudeMainModelIsItsID(t *testing.T) {
	home, path := claudeAliasHome(t)
	a := claude(home)
	model := func() string { m, _ := edit.GetJSON(path, "model"); return m }
	for _, main := range []string{"anth/claude-opus-4-7", "anth/claude-sonnet-4-6", "deepseek/pro"} {
		if err := a.Field("model").Set(main); err != nil {
			t.Fatal(err)
		}
		if m := strings.TrimSuffix(model(), "[1m]"); m != main {
			t.Fatalf("%s: settings.json model is %q, want the id", main, model())
		}
		if got := a.Field("model").Get(); got != main {
			t.Fatalf("%s: shown as %q", main, got)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if m := strings.TrimSuffix(model(), "[1m]"); m != main {
			t.Fatalf("%s: after Sync %q", main, model())
		}
	}

	// the alias an older magpie wrote, which stashed no word, goes back
	// to the id
	gone := desktopCodeHere(t, home)
	if err := a.Field("model").Set("deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if m := model(); !contains(claudeAliases, strings.TrimSuffix(m, "[1m]")) {
		t.Fatalf("Desktop's Code tab off magpie: model %q, want an alias", m)
	}
	gone()
	forget(here(home).key("claude.main_word"))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if m := model(); m != "deepseek/pro" {
		t.Fatalf("an older magpie's alias after Sync: %q, want deepseek/pro", m)
	}

	// and so does one this magpie wrote while Desktop's Code tab was here
	gone = desktopCodeHere(t, home)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if m := model(); !contains(claudeAliases, strings.TrimSuffix(m, "[1m]")) {
		t.Fatalf("Desktop's Code tab back: model %q after Sync, want an alias", m)
	}
	gone()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if m := model(); m != "deepseek/pro" {
		t.Fatalf("Desktop's Code tab gone: model %q after Sync, want deepseek/pro", m)
	}

	// a model the user set themselves is never rewritten: a tier row of
	// /model they picked too
	for _, own := range []string{"sonnet", "claude-haiku-9", "own/xyz", "opusplan"} {
		if err := edit.SetJSON(path, edit.KV{Path: "model", Value: own}); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if m := model(); m != own {
			t.Fatalf("the user's %q became %q", own, m)
		}
	}
}

// TestClaudeMainModelIsAnAliasForDesktop (iryan_sun on X): Claude
// Desktop's Code tab runs Claude Code on the user's own subscription with
// the provider routing managed by the host, so it drops the settings.json
// env (the gateway's address, the tiers) but still takes the top-level
// "model". magpie's provider-prefixed id there went to Anthropic, which
// doesn't know it, and every request failed (WebFetch among them). While
// that Code tab is here and Desktop is not on magpie, the main model is
// written as the alias of the tier that carries it, which the env gives
// magpie's model and Anthropic's own gives the real tier.
func TestClaudeMainModelIsAnAliasForDesktop(t *testing.T) {
	home, path := claudeAliasHome(t)
	desktopCodeHere(t, home)
	a := claude(home)
	for _, main := range []string{"anth/claude-opus-4-7", "anth/claude-sonnet-4-6", "deepseek/pro"} {
		if err := a.Field("model").Set(main); err != nil {
			t.Fatal(err)
		}
		m, _ := edit.GetJSON(path, "model")
		if strings.Contains(m, "/") || !contains(claudeAliases, strings.TrimSuffix(m, "[1m]")) {
			t.Fatalf("%s: settings.json model is %q, which Anthropic's API doesn't know", main, m)
		}
		if got, _ := edit.GetJSON(path, "env."+tierEnv(strings.TrimSuffix(m, "[1m]"))); strings.TrimSuffix(got, "[1m]") != main {
			t.Fatalf("%s: the alias %q is on %q", main, m, got)
		}
		if got := a.Field("model").Get(); got != main {
			t.Fatalf("%s: shown as %q", main, got)
		}
		if got := claudeMain(path); got != main {
			t.Fatalf("%s: claudeMain %q", main, got)
		}
	}
	// a Sync leaves it as it is, and a settings.json an older magpie wrote
	// with the prefixed id is brought to the alias
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "deepseek/pro"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if m, _ := edit.GetJSON(path, "model"); strings.Contains(m, "/") {
		t.Fatalf("after Sync: %q", m)
	}
	if got := a.Field("model").Get(); got != "deepseek/pro" {
		t.Fatalf("after Sync shown as %q", got)
	}
	// a model the user set themselves is never rewritten
	for _, own := range []string{"claude-haiku-9", "own/xyz", "opusplan"} {
		if err := edit.SetJSON(path, edit.KV{Path: "model", Value: own}); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if m, _ := edit.GetJSON(path, "model"); m != own {
			t.Fatalf("the user's %q became %q", own, m)
		}
	}
	if err := edit.SetJSON(path, edit.KV{Path: "model", Value: "deepseek/pro"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	// Disconnect leaves no alias on magpie's tiers behind
	if err := a.Unwire(); err != nil {
		t.Fatal(err)
	}
	if m, has := edit.GetJSON(path, "model"); has && m != "" {
		t.Fatalf("after Unwire: model %q", m)
	}
}

// writtenModel is settings.json's main model as the id it stands for: an
// alias magpie wrote resolved through its tier's env, anything else as is.
func writtenModel(path string) string {
	m, _ := edit.GetJSON(path, "model")
	if t := strings.TrimSuffix(m, "[1m]"); contains(claudeTiers, t) {
		v, _ := edit.GetJSON(path, "env."+tierEnv(t))
		return v
	}
	return m
}
