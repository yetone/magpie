package codexcat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// A model a relay lists in Codex's shape is given to Codex with the tool
// search, though the relay's entry says there is none or says nothing: the
// gateway runs the search for it. Without it Codex writes every MCP tool
// into each request, and into exec's description where the entry is of
// code_mode_only (CyberCaius on Discord: 482 tools took 267K tokens). The
// rest of the relay's entry stays, and one of Codex's own models served by
// another magpie is as its entry says.
func TestListedEntryHasToolSearch(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("CODEX_HOME", filepath.Join(h, ".codex"))
	entry := func(slug, more string) json.RawMessage {
		return json.RawMessage(`{"slug":"` + slug + `","description":"d","base_instructions":"p","shell_type":"shell_command","supported_reasoning_levels":[]` + more + `}`)
	}
	var got struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(Catalog([]catalog.Model{
		{ID: "relay/off", Name: "off", Codex: entry("off", `,"supports_search_tool":false,"tool_mode":"code_mode_only"`)},
		{ID: "relay/unsaid", Name: "unsaid", Codex: entry("unsaid", `,"tool_mode":"code_mode_only"`)},
		{ID: "relay/plain", Name: "plain", Codex: entry("plain", `,"supports_search_tool":false`)},
		{ID: "relay/on", Name: "on", Codex: entry("on", `,"supports_search_tool":true`)},
		{ID: "office/codex/gpt-old", Name: "old", Codex: entry("codex/gpt-old", `,"supports_search_tool":false`)},
	}), &got); err != nil {
		t.Fatal(err)
	}
	by := map[string]map[string]any{}
	for _, e := range got.Models {
		slug, _ := e["slug"].(string)
		by[slug] = e
	}
	for slug, want := range map[string]bool{"relay/off": true, "relay/unsaid": true, "relay/plain": true, "relay/on": true, "office/codex/gpt-old": false} {
		if by[slug] == nil {
			t.Fatalf("no %s", slug)
		}
		if v := by[slug]["supports_search_tool"]; v != want {
			t.Errorf("%s: supports_search_tool %v, want %v", slug, v, want)
		}
	}
	for _, slug := range []string{"relay/off", "relay/unsaid"} {
		if v := by[slug]["tool_mode"]; v != "code_mode_only" {
			t.Errorf("%s: tool_mode %v, want the relay's", slug, v)
		}
	}
	if _, err := os.Stat(filepath.Join(h, ".codex", "models_cache.json")); err == nil {
		t.Error("the test's Codex has a cache: its entries would stand in for the relay's")
	}
}
