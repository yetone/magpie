package agent

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// Regression test for #10997: claudeModelKey matches claudeSameModel semantics
// (case-insensitive, ignoring fixed effort suffix and [1m]), and writePicker
// via Claude Code's Sync deduplicates large model catalogs in O(N) without
// O(N²) json.Unmarshal loops.
func TestClaudeModelKeyMatchesSameModel(t *testing.T) {
	pairs := [][3]any{
		// EqualFold joins long s and final sigma, but keeps dotted I distinct.
		{"relay/S:high[1m]", "relay/ſ", true},
		{"relay/Σ", "relay/ς", true},
		{"relay/İ", "relay/i", false},
		{"relay/claude-sonnet-4-6", "RELAY/CLAUDE-SONNET-4-6", true},
		{"relay/claude-sonnet-4-6[1m]", "relay/claude-sonnet-4-6", true},
		{"relay/claude-sonnet-4-6:high[1m]", "relay/claude-sonnet-4-6:low", true},
		{"relay/claude-sonnet-4-6", "relay/claude-opus-4-6", false},
	}
	for _, p := range pairs {
		a, b, want := p[0].(string), p[1].(string), p[2].(bool)
		if got := claudeSameModel(a, b); got != want {
			t.Fatalf("claudeSameModel(%q, %q) = %v, want %v", a, b, got, want)
		}
		if got := (claudeModelKey(a) == claudeModelKey(b)); got != want {
			t.Fatalf("claudeModelKey(%q)==claudeModelKey(%q) = %v, want %v", a, b, got, want)
		}
	}
}

func TestClaudeWritePickerDedupsLargeCatalogEndToEnd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	const total = 1000
	models := make([]string, total)
	for i := range total {
		models[i] = fmt.Sprintf("model-%04d", i)
	}
	if err := provider.Save(provider.Provider{
		ID:     "bigrelay",
		Name:   "Big Relay",
		Chat:   "http://127.0.0.1:1/v1",
		Key:    "k",
		Models: models,
	}); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(home, ".claude", "settings.json")
	// Seed a user-owned row (different case + [1m]) that collides with
	// bigrelay/model-0000 and must be preserved once without a duplicate
	// magpie row.
	writeFile(t, path, `{"theme":"dark","modelPicker":{"options":[{"model":"BIGRELAY/MODEL-0000[1m]","label":"My Custom 0","description":"user owned"}]}}`)

	a := claude(home)
	if err := a.Apply("model", "bigrelay/model-0001"); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)

	var picker struct {
		Options []struct {
			Model       string `json:"model"`
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	}
	raw, ok := edit.GetJSON(path, "modelPicker")
	if !ok {
		t.Fatal("modelPicker missing from settings.json")
	}
	if err := json.Unmarshal([]byte(raw), &picker); err != nil {
		t.Fatalf("modelPicker unmarshal: %v", err)
	}
	if len(picker.Options) < total {
		t.Fatalf("picker options = %d, want >= %d", len(picker.Options), total)
	}
	var userZeroCount, magpieZeroCount int
	for _, o := range picker.Options {
		if claudeSameModel(o.Model, "bigrelay/model-0000") {
			if o.Description == "user owned" {
				userZeroCount++
			} else {
				magpieZeroCount++
			}
		}
	}
	if userZeroCount != 1 || magpieZeroCount != 0 {
		t.Fatalf("model-0000 counts: user=%d magpie=%d, want 1 and 0", userZeroCount, magpieZeroCount)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("Sync with %d picker options took %v (expected linear O(N))", total, elapsed)
	}
}
