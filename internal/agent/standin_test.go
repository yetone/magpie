package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

func TestClaudeStandIn(t *testing.T) {
	syncHome(t)
	mustSave(t, provider.Provider{ID: "a", Name: "A", Key: "k", Anthropic: "http://127.0.0.1:1/v1", Models: []string{"main", "small", "big", "mid", "fab"}})
	path := filepath.Join(t.TempDir(), "settings.json")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"env":{"ANTHROPIC_BASE_URL":"` + gateway.URL() + `","ANTHROPIC_MODEL":"a/main","ANTHROPIC_DEFAULT_HAIKU_MODEL":"a/small","ANTHROPIC_DEFAULT_OPUS_MODEL":"a/big"}}`)
	for asked, want := range map[string]string{
		"claude-haiku-4-5-20251001": "a/small",
		"claude-opus-5-5":           "a/big",
		"claude-sonnet-5":           "a/main", // a tier without a model follows the main one
		"gpt-5":                     "a/main",
	} {
		if got := claudeStandIn(path, asked); got != want {
			t.Errorf("%s: %q, want %q", asked, got, want)
		}
	}
	// every version of a family is its tier's; the main model, named by
	// its own id, is the main model's
	write(`{"env":{"ANTHROPIC_BASE_URL":"` + gateway.URL() + `","ANTHROPIC_MODEL":"claude-opus-5[1m]","ANTHROPIC_DEFAULT_OPUS_MODEL":"a/big:high[1m]","ANTHROPIC_DEFAULT_SONNET_MODEL":"a/mid","ANTHROPIC_DEFAULT_FABLE_MODEL":"a/fab[1m]"}}`)
	for asked, want := range map[string]string{
		"claude-opus-5":              "claude-opus-5[1m]",
		"claude-opus-5-5":            "a/big:high[1m]",
		"claude-sonnet-5-5-20261001": "a/mid",
		"claude-fable-5-1[1m]":       "a/fab[1m]",
	} {
		if got := claudeStandIn(path, asked); got != want {
			t.Errorf("%s: %q, want %q", asked, got, want)
		}
	}
	// a tier on a model magpie no longer serves asks for that model by
	// its own id: the main model stands in, not the same id again (which
	// the gateway takes for none, a 404)
	write(`{"env":{"ANTHROPIC_BASE_URL":"` + gateway.URL() + `","ANTHROPIC_MODEL":"a/main","ANTHROPIC_DEFAULT_HAIKU_MODEL":"gone/claude-haiku-4-5:low","ANTHROPIC_DEFAULT_OPUS_MODEL":"gone/claude-opus-5[1m]","ANTHROPIC_SMALL_FAST_MODEL":"gone/claude-haiku-4-5"}}`)
	for asked, want := range map[string]string{
		"gone/claude-haiku-4-5": "a/main",
		"gone/claude-opus-5":    "a/main",
	} {
		if got := claudeStandIn(path, asked); got != want {
			t.Errorf("tier on a gone model, %s: %q, want %q", asked, got, want)
		}
	}
	// Claude Code on Anthropic's own endpoint: nothing stands in
	write(`{"env":{"ANTHROPIC_MODEL":"a/main"}}`)
	if got := claudeStandIn(path, "claude-haiku-4-5"); got != "" {
		t.Errorf("not routed: %q", got)
	}
	if got := StandIn("gemini", "claude-haiku-4-5"); got != "" {
		t.Errorf("another agent: %q", got)
	}
}

// Codex on magpie as its provider asks for its auto-review by OpenAI's
// name, codex-auto-review (shihao H on X: 404 magpie knows no model
// "codex-auto-review"); it goes to the model Codex is set to. Signed in
// (routed by openai_base_url) or not routed, nothing stands in.
func TestCodexStandIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("model = \"deepseek/deepseek-v4\"\nmodel_provider = \"magpie\"\n\n[model_providers.magpie]\nname = \"magpie\"\n")
	if got := StandIn("codex", "codex-auto-review"); got != "deepseek/deepseek-v4" {
		t.Errorf("magpie as provider: %q", got)
	}
	// the gateway knows the request as Codex's by its User-Agent
	for _, ua := range []string{
		"codex_cli_rs/0.160.0 (Mac OS 26.6.0; arm64) Apple_Terminal/455",
		"Codex Desktop/0.160.0",
		"acp-extension-codex/0.160.1 (Mac OS 26.2.0; arm64) unknown (acp-extension-codex; 0.9.0)",
	} {
		if got := usage.AgentOf(ua); got != "codex" {
			t.Errorf("%s: agent %q", ua, got)
		}
	}
	write("model = \"gpt-5.5\"\nopenai_base_url = \"" + gateway.URL() + gateway.CodexPath + "\"\n")
	if got := StandIn("codex", "codex-auto-review"); got != "" {
		t.Errorf("signed in: %q", got)
	}
	write("model = \"gpt-5.5\"\n")
	if got := StandIn("codex", "codex-auto-review"); got != "" {
		t.Errorf("not routed: %q", got)
	}
}

// clt00_1 on X: with Claude Code open in several terminals, a /model pick
// in one moved every other's turns onto it. Claude Code keeps each
// session's own pick and asks for it by its id; settings.json's "model"
// says only the last one, and magpie's tiers follow that. A Claude id
// /model lists (the Claude subscription's bare id, a found group's name)
// went to its tier, so the other terminals ran on the new pick. A model of
// /model's list magpie serves is now the session's own; an id the list
// doesn't give, or one no longer served, still goes to its tier.
func TestClaudeEachSessionKeepsItsPick(t *testing.T) {
	syncHome(t)
	mustSave(t, provider.Provider{ID: "a", Name: "A", Key: "k", Anthropic: "http://127.0.0.1:1/v1", Models: []string{"claude-opus-4-8", "claude-sonnet-5", "gpt-6"}})
	path := filepath.Join(t.TempDir(), "settings.json")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// terminal A picked claude-opus-4-8 last, and the tiers followed it;
	// terminal B is still on claude-sonnet-5, picked before
	settings := func(extra string) string {
		return `{"model":"claude-opus-4-8[1m]","env":{"ANTHROPIC_BASE_URL":"` + gateway.URL() + `","ANTHROPIC_DEFAULT_OPUS_MODEL":"claude-opus-4-8[1m]","ANTHROPIC_DEFAULT_SONNET_MODEL":"claude-opus-4-8[1m]","ANTHROPIC_DEFAULT_HAIKU_MODEL":"a/gpt-6"` + extra + `},` +
			`"modelPicker":{"options":[{"model":"claude-opus-4-8[1m]","label":"Opus","description":"via magpie"},{"model":"claude-sonnet-5","label":"Sonnet 5","description":"via magpie"},{"model":"claude-opus-9","label":"Gone","description":"via magpie"},{"model":"a/gpt-6","label":"GPT","description":"via magpie"},{"model":"sonnet","label":"Sonnet tier","description":"via magpie"}]}}`
	}
	write(settings(""))
	for asked, want := range map[string]string{
		"claude-sonnet-5":     "claude-sonnet-5", // B's own pick
		"claude-sonnet-5[1m]": "claude-sonnet-5[1m]",
		"claude-opus-4-8":     "claude-opus-4-8[1m]", // A's, the main model
		"claude-sonnet-4-6":   "claude-opus-4-8[1m]", // not in /model: its tier
		"claude-opus-9":       "claude-opus-4-8[1m]", // listed, served no more: its tier
	} {
		if got := claudeStandIn(path, asked); got != want {
			t.Errorf("%s: %q, want %q", asked, got, want)
		}
	}
	// the user's own row in /model is a pick too
	write(strings.Replace(settings(`,"`+claudeCustomOptionEnv+`":"claude-sonnet-5"`), `{"model":"claude-sonnet-5","label":"Sonnet 5","description":"via magpie"},`, "", 1))
	if got := claudeStandIn(path, "claude-sonnet-5"); got != "claude-sonnet-5" {
		t.Errorf("the user's own row: %q", got)
	}
	// with no list of magpie's, a Claude id goes to its tier as before
	write(`{"model":"claude-opus-4-8","env":{"ANTHROPIC_BASE_URL":"` + gateway.URL() + `","ANTHROPIC_DEFAULT_SONNET_MODEL":"claude-opus-4-8"}}`)
	if got := claudeStandIn(path, "claude-sonnet-5"); got != "claude-opus-4-8" {
		t.Errorf("no list: %q", got)
	}
}
