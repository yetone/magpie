package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// provider.ClaudeThroughMagpie, which keeps Claude Code's sign-in where the
// user put it while its requests go through the gateway (oreoft on
// Discord), is told by Claude Code's own settings.json: its
// ANTHROPIC_BASE_URL at the gateway, whether Claude Code sends magpie's key
// or its claude.ai sign-in there; not at Anthropic's or with none.
func TestClaudeThroughMagpieReadsItsSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	path := filepath.Join(home, ".claude", "settings.json")

	if provider.ClaudeThroughMagpie() {
		t.Fatal("no settings.json, and Claude Code counted routed through magpie")
	}
	for _, c := range []struct {
		settings string
		want     bool
	}{
		{`{"env": {"ANTHROPIC_BASE_URL": "` + gateway.URL() + `", "ANTHROPIC_AUTH_TOKEN": "` + gateway.Token + `"}}`, true},
		// its claude.ai sign-in kept: the connectors work, and the
		// requests still go through magpie
		{`{"env": {"ANTHROPIC_BASE_URL": "` + gateway.URL() + `", "ANTHROPIC_AUTH_TOKEN": ""}}`, true},
		{`{"env": {"ANTHROPIC_BASE_URL": "https://api.anthropic.com"}}`, false},
		{`{"model": "opus"}`, false},
	} {
		writeFile(t, path, c.settings)
		if got := provider.ClaudeThroughMagpie(); got != c.want {
			t.Errorf("%s: routed through magpie %v, want %v", c.settings, got, c.want)
		}
	}
}

// provider.ClaudeFolderThroughMagpie asks the same of another Claude Code
// config folder's settings.json (a session's own: a carry to claude-magpie
// is offered only when plain claude there doesn't go through magpie), not
// of the one magpie's claude row has.
func TestClaudeFolderThroughMagpieReadsThatFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	own, desk := filepath.Join(home, ".claude"), filepath.Join(home, ".claude-magpie-desktop")
	writeFile(t, filepath.Join(own, "settings.json"), `{"env": {"ANTHROPIC_BASE_URL": "https://api.anthropic.com"}}`)
	writeFile(t, filepath.Join(desk, "settings.json"), `{"env": {"ANTHROPIC_BASE_URL": "`+gateway.URL()+`", "ANTHROPIC_AUTH_TOKEN": "`+gateway.Token+`"}}`)
	if !provider.ClaudeFolderThroughMagpie(desk) || provider.ClaudeFolderThroughMagpie(own) {
		t.Fatalf("wired folder %v, own folder %v; want true, false",
			provider.ClaudeFolderThroughMagpie(desk), provider.ClaudeFolderThroughMagpie(own))
	}
	if provider.ClaudeFolderThroughMagpie(filepath.Join(home, ".claude-none")) {
		t.Fatal("a folder with no settings.json counted routed through magpie")
	}
}
