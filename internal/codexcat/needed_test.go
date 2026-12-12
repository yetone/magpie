package codexcat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// codexReads is what codex-rs's ModelInfo (protocol/src/openai_models.rs,
// rust-v0.176.0-alpha.10, the CLI in Codex desktop 26.1204) requires of
// each entry of a model_catalog_json: the fields it declares with no serde
// default, and the instructions its legacy-base reader asks for. A field
// left out is nil here; one of a type Codex can't read fails the decode.
type codexReads struct {
	Slug        *string `json:"slug"`
	DisplayName *string `json:"display_name"`
	Levels      *[]struct {
		Effort      *string `json:"effort"`
		Description *string `json:"description"`
	} `json:"supported_reasoning_levels"`
	Shell      *string `json:"shell_type"`
	Visibility *string `json:"visibility"`
	InAPI      *bool   `json:"supported_in_api"`
	Priority   *int32  `json:"priority"`
	Verbosity  *bool   `json:"support_verbosity"`
	Truncation *struct {
		Mode  *string `json:"mode"`
		Limit *int64  `json:"limit"`
	} `json:"truncation_policy"`
	Tools        *[]string `json:"experimental_supported_tools"`
	Instructions *string   `json:"base_instructions"`
	Description  *string   `json:"description"`
	DefVerbosity *string   `json:"default_verbosity"`
	ApplyPatch   *string   `json:"apply_patch_tool_type"`
}

// codexParses fails t for each entry of the catalog b that Codex 0.176
// would fail the whole catalog on.
func codexParses(t *testing.T, b []byte) map[string]map[string]any {
	t.Helper()
	var raw struct {
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	by := map[string]map[string]any{}
	for _, m := range raw.Models {
		var e codexReads
		if err := json.Unmarshal(m, &e); err != nil {
			t.Errorf("Codex can't read %s: %v", m, err)
			continue
		}
		slug := ""
		if e.Slug != nil {
			slug = *e.Slug
		}
		bad := func(field string) { t.Errorf("%s: Codex fails the catalog on its %s", slug, field) }
		if e.Slug == nil || e.DisplayName == nil || e.InAPI == nil || e.Priority == nil || e.Verbosity == nil {
			bad("slug, display_name, supported_in_api, priority or support_verbosity")
		}
		if e.Levels == nil {
			bad("supported_reasoning_levels")
		} else {
			for _, l := range *e.Levels {
				if l.Effort == nil || *l.Effort == "" || l.Description == nil {
					bad("supported_reasoning_levels")
				}
			}
		}
		if e.Shell == nil || !slices.Contains([]string{"unified_exec", "disabled", "default", "local", "shell_command"}, *e.Shell) {
			bad("shell_type")
		}
		if e.Visibility == nil || !slices.Contains([]string{"list", "hide", "none"}, *e.Visibility) {
			bad("visibility")
		}
		if e.Truncation == nil || e.Truncation.Mode == nil || e.Truncation.Limit == nil || *e.Truncation.Mode != "tokens" && *e.Truncation.Mode != "bytes" {
			bad("truncation_policy")
		}
		if e.Tools == nil {
			bad("experimental_supported_tools")
		}
		if e.Instructions == nil || *e.Instructions == "" {
			bad("base_instructions")
		}
		if e.DefVerbosity != nil && !slices.Contains([]string{"low", "medium", "high"}, *e.DefVerbosity) {
			bad("default_verbosity")
		}
		if e.ApplyPatch != nil && *e.ApplyPatch != "freeform" {
			bad("apply_patch_tool_type")
		}
		var o map[string]any
		json.Unmarshal(m, &o)
		by[slug] = o
	}
	return by
}

// A relay that lists its models in Codex's shape (asked with Codex's
// client_version) with fewer fields than Codex requires: its entries go
// into Codex's catalog with the rest of what Codex needs from magpie's own
// entry for the model, and what the relay said stays (LemonFish233 on X:
// six such entries, without truncation_policy, kept Codex desktop from
// starting). The entry has the fields Codex's "missing field
// `truncation_policy`" shows it had: every required one declared before
// it, and the instructions magpie takes such an entry by
// (catalog.CodexEntry).
func TestRelayEntryCodexCanRead(t *testing.T) {
	relay := json.RawMessage(`{"slug":"glm-5","display_name":"GLM-5","supported_reasoning_levels":[{"effort":"low","description":"Quick"},{"effort":"high","description":"Deep"}],"shell_type":"shell_command","support_verbosity":false,"base_instructions":"You are a coding agent."}`)
	levels, ok := catalog.CodexLevels(relay)
	if !ok {
		t.Fatal("the relay's entry isn't taken as a Codex entry")
	}
	ms := []catalog.Model{{ID: "relay/glm-5", Name: "GLM-5", Efforts: levels, Codex: relay}}
	got := codexParses(t, Catalog(ms))["relay/glm-5"]
	if got == nil {
		t.Fatalf("relay/glm-5 isn't in the catalog")
	}
	if got["base_instructions"] != "You are a coding agent." || got["shell_type"] != "shell_command" {
		t.Errorf("the relay's own values weren't kept: %v", got)
	}
	if tp, _ := got["truncation_policy"].(map[string]any); tp["mode"] != "tokens" || tp["limit"] != float64(10000) {
		t.Errorf("truncation_policy %v, want magpie's own entry's", got["truncation_policy"])
	}
	if ls, _ := got["supported_reasoning_levels"].([]any); len(ls) != 2 || ls[0].(map[string]any)["description"] != "Quick" {
		t.Errorf("the relay's levels weren't kept: %v", got["supported_reasoning_levels"])
	}
}

// A field the vendor wrote in a form Codex can't read takes magpie's
// value, and one Codex reads stays as the vendor wrote it.
func TestVendorEntryUnreadableFields(t *testing.T) {
	odd := json.RawMessage(`{"slug":"m1","display_name":"M1","supported_reasoning_levels":[{"effort":"high","description":"High"}],"shell_type":"shell","base_instructions":"p","support_verbosity":"no","truncation_policy":{"mode":"lines","limit":10},"experimental_supported_tools":null,"apply_patch_tool_type":"function","default_verbosity":"loud","description":7}`)
	fine := json.RawMessage(`{"slug":"m2","display_name":"M2","supported_reasoning_levels":[{"effort":"high","description":"High"}],"shell_type":"disabled","base_instructions":"p","support_verbosity":true,"default_verbosity":"low","truncation_policy":{"mode":"bytes","limit":5000},"experimental_supported_tools":["read_file"],"apply_patch_tool_type":null,"supports_parallel_tool_calls":false,"supports_reasoning_summaries":true}`)
	ms := []catalog.Model{
		{ID: "v/m1", Name: "M1", Efforts: []string{"high"}, Codex: odd},
		{ID: "v/m2", Name: "M2", Efforts: []string{"high"}, Codex: fine},
	}
	by := codexParses(t, Catalog(ms))
	m1, m2 := by["v/m1"], by["v/m2"]
	if m1["shell_type"] != "unified_exec" || m1["apply_patch_tool_type"] != "freeform" || m1["support_verbosity"] != false {
		t.Errorf("v/m1 kept what Codex can't read: %v", m1)
	}
	if tp, _ := m2["truncation_policy"].(map[string]any); tp["mode"] != "bytes" || tp["limit"] != float64(5000) {
		t.Errorf("v/m2's truncation_policy %v, want the vendor's", m2["truncation_policy"])
	}
	if m2["shell_type"] != "disabled" || m2["support_verbosity"] != true || m2["default_verbosity"] != "low" ||
		m2["supports_parallel_tool_calls"] != false || m2["apply_patch_tool_type"] != nil {
		t.Errorf("v/m2 lost the vendor's values: %v", m2)
	}
	if ts, _ := m2["experimental_supported_tools"].([]any); len(ts) != 1 || ts[0] != "read_file" {
		t.Errorf("v/m2's experimental_supported_tools %v", m2["experimental_supported_tools"])
	}
}

// An entry of Codex's own cache that a later Codex requires more of (one
// written by an older Codex) is completed the same way.
func TestOwnCacheEntryCodexCanRead(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("CODEX_HOME", filepath.Join(h, ".codex"))
	os.MkdirAll(filepath.Join(h, ".codex"), 0o755)
	cache := `{"etag":"e1","models":[{"slug":"gpt-6-astra","display_name":"GPT-6-Astra","description":"Latest.","base_instructions":"You are Codex","shell_type":"shell_command","supported_reasoning_levels":[{"effort":"low","description":"Fast"}],"visibility":"list","supported_in_api":true,"priority":1,"support_verbosity":true}]}`
	if err := os.WriteFile(catalog.CodexModelsCache(), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	by := codexParses(t, Catalog([]catalog.Model{{ID: "codex/gpt-6-astra", Name: "GPT-6-Astra", Efforts: []string{"low"}}}))
	if e := by["codex/gpt-6-astra"]; e == nil || e["support_verbosity"] != true || e["description"] != "Latest." {
		t.Errorf("codex/gpt-6-astra: %v", e)
	}
}
