package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// Claude Code's permission mode is the user's own setting (EricChenChannel
// on X): the Agents page gets it apart from the row's pickers, as the
// agent's own, with what settings.json holds and every mode to pick.
func TestClaudePermissionModeSentAsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	path := filepath.Join(home, ".claude", "settings.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(`{"permissions": {"defaultMode": "bypassPermissions"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := agent.Find("claude")
	if err != nil {
		t.Fatal(err)
	}
	vals := a.Values()
	for _, f := range agentFields(a, vals) {
		if f.Key == "permission_mode" {
			t.Error("the permission mode is among the row's pickers")
		}
	}
	own := ownFields(a, vals)
	if len(own) != 1 || own[0].Key != "permission_mode" || own[0].Value != "bypassPermissions" || len(own[0].Options) != 6 {
		t.Fatalf("the agent's own settings: %+v", own)
	}
}

// Pi's prompt cache key mode and session affinity format (#8313) are set on
// the CLI and carried by a sync: Pi has both fields, and the Agents page
// gets neither, among its pickers or its own settings.
func TestPiCompatFieldsNotDrawn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	a, err := agent.Find("pi")
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"prompt_cache_key_mode", "session_affinity_format"}
	for _, k := range keys {
		if f := a.Field(k); f == nil || !f.CLI {
			t.Fatalf("Pi's %s: %+v", k, f)
		}
	}
	vals := a.Values()
	for _, f := range append(agentFields(a, vals), ownFields(a, vals)...) {
		if slices.Contains(keys, f.Key) {
			t.Errorf("the Agents page gets Pi's %s", f.Key)
		}
	}
}

// Antigravity's flash and flash-lite models (models.tiers) are written
// only while the app is on magpie: off it they offer nothing and hold
// nothing, and the Agents page gets neither, so its Advanced has no
// picker that can't be used; on it, both come as its own settings.
func TestAntigravityTiersSentOnlyOnMagpie(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("AGY_LLM_GATEWAY_URL", "")
	if err := provider.Save(provider.Provider{ID: "anth", Name: "Anth", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-sonnet-5"}}); err != nil {
		t.Fatal(err)
	}
	a, err := agent.Find("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	keys := func() []string {
		var out []string
		for _, f := range ownFields(a, a.Values()) {
			out = append(out, f.Key)
		}
		return out
	}
	if got := keys(); slices.Contains(got, "flash") || slices.Contains(got, "flashlite") {
		t.Errorf("off magpie, the Agents page gets %q", got)
	}
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if got := keys(); !slices.Contains(got, "flash") || !slices.Contains(got, "flashlite") {
		t.Errorf("on magpie, the Agents page gets %q", got)
	}
	for _, f := range agentFields(a, a.Values()) {
		if f.Key == "flash" || f.Key == "flashlite" {
			t.Errorf("%s is among the row's pickers", f.Key)
		}
	}
}
