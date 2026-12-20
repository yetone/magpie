package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #10904: T3 Code's magpie-codex-models.json runs Codex, so it honors both a
// routing group's own Compact at (g.Compact) and Codex's Long conversations
// (AgentCompacts["codex"]) consistently with Codex itself.
func TestT3CodexCatalogHonorsGroupCompactAndCodexLongConversations(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("T3CODE_HOME", filepath.Join(home, ".t3"))

	if err := provider.Save(provider.Provider{
		ID:       "relay",
		Name:     "Relay",
		Key:      "k",
		Chat:     "http://127.0.0.1:1/v1",
		Models:   []string{"m1"},
		Contexts: map[string]int{"*": 1000000},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "mix",
		Name:    "永不卡住",
		Members: []string{"relay/m1"},
		Context: 512000,
	}); err != nil {
		t.Fatal(err)
	}

	settingsPath := filepath.Join(home, ".t3", "userdata", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	readEntry := func() (window, compact int) {
		t.Helper()
		if err := t3CodexCatalogPut(settingsPath); err != nil {
			t.Fatal(err)
		}
		var out struct {
			Models []struct {
				Slug    string `json:"slug"`
				Context int    `json:"context_window"`
				Compact int    `json:"auto_compact_token_limit"`
			} `json:"models"`
		}
		raw, err := os.ReadFile(t3CodexCatalog(settingsPath))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
		for _, m := range out.Models {
			if m.Slug == "group/mix" {
				return m.Context, m.Compact
			}
		}
		t.Fatalf("group/mix missing from %s", raw)
		return 0, 0
	}

	// 1. Default Long conversations + custom 512K group context: full 512K window (no 272K auto_compact clamp)
	if w, c := readEntry(); w != 512000 || c != 0 {
		t.Fatalf("default compact + 512K group: window=%d compact=%d, want 512000 and 0", w, c)
	}

	// 2. Codex's own Long conversations set to 256K: T3 Code's Codex catalog follows Codex's 256K
	if err := provider.SetAgentCompact("codex", &settings.AgentCompact{At: 256000}); err != nil {
		t.Fatal(err)
	}
	if w, c := readEntry(); w != 512000 || c != 256000 {
		t.Fatalf("codex own 256K + 512K group: window=%d compact=%d, want 512000 and 256000", w, c)
	}

	// 3. Group's own Compact at (400K) overrides Codex's Long conversations (256K)
	if err := provider.SaveGroup(provider.Group{
		ID:      "mix",
		Name:    "永不卡住",
		Members: []string{"relay/m1"},
		Context: 512000,
		Compact: 400000,
	}); err != nil {
		t.Fatal(err)
	}
	if w, c := readEntry(); w != 512000 || c != 400000 {
		t.Fatalf("group own 400K over codex 256K: window=%d compact=%d, want 512000 and 400000", w, c)
	}
}
