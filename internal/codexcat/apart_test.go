package codexcat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// An entry with something that tells it apart (catalog.Model.Apart) says
// it in its display_name alone, whether magpie makes the entry, its vendor
// lists it, or it is Codex's own: the description, which Codex puts in
// spawn_agent's list of models upstream, is as it was.
func TestCodexApartInDisplayNameOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"models":[
		{"slug":"gpt-6.1-sol","display_name":"GPT-6.1-Sol","description":"Frontier agentic coding model.","priority":3,"visibility":"list"}]}`), 0o644)
	listed := json.RawMessage(`{"slug":"gpt-6.1-sol","display_name":"GPT-6.1-Sol","description":"Frontier agentic coding model.","base_instructions":"x","supported_reasoning_levels":[],"shell_type":"shell_command","visibility":"list"}`)
	var got struct {
		Models []struct {
			Name string `json:"display_name"`
			Desc string `json:"description"`
		} `json:"models"`
	}
	if err := json.Unmarshal(Catalog([]catalog.Model{
		{ID: "codex/gpt-6.1-sol", Name: "GPT-6.1-Sol · Codex", Apart: "codex"},
		{ID: "codex-b/gpt-6.1-sol", Name: "GPT-6.1-Sol · Codex", Apart: "codex-b", Images: true},
		{ID: "relay/gpt-6.1-sol", Name: "GPT-6.1-Sol · Relay", Apart: "relay", Codex: listed},
		{ID: "or/glm-5.3", Name: "GLM-5.3 · OpenRouter", Images: true},
	}), &got); err != nil || len(got.Models) != 4 {
		t.Fatalf("%v %v", err, got)
	}
	want := [][2]string{
		{"GPT-6.1-Sol · Codex · codex", "Frontier agentic coding model."},
		{"GPT-6.1-Sol · Codex · codex-b", "GPT-6.1-Sol · Codex via magpie"},
		{"GPT-6.1-Sol · Relay · relay", "Frontier agentic coding model. via magpie"},
		{"GLM-5.3 · OpenRouter", "GLM-5.3 · OpenRouter via magpie"},
	}
	for i, m := range got.Models {
		if [2]string{m.Name, m.Desc} != want[i] {
			t.Errorf("entry %d: %q, %q; want %q", i, m.Name, m.Desc, want[i])
		}
	}
}

// A model under the name the user gave its subscription (catalog.Model.
// Shown, VIDDsys39 on X) has it in its display_name alone too, however its
// entry is made: the description is by its vendor's name.
func TestCodexShownInDisplayNameOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := func(id string, images bool, listed string) catalog.Model {
		return catalog.Model{ID: id, Name: "GPT-6 Luna · Copilot", Shown: "GPT-6 Luna · C", Images: images, Codex: json.RawMessage(listed)}
	}
	noted := m("copilot/noted", true, "")
	noted.Note = "Fast"
	var got struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(Catalog([]catalog.Model{
		m("copilot/made", true, ""), noted, m("copilot/text", false, ""),
		m("copilot/listed", true, `{"slug":"gpt-6-luna","base_instructions":"x"}`),
	}), &got); err != nil || len(got.Models) != 4 {
		t.Fatalf("%v %v", err, got)
	}
	for i, want := range []string{
		"GPT-6 Luna · Copilot via magpie",
		"Fast via magpie",
		"GPT-6 Luna · Copilot (text only: Accepts images is in its provider's Model settings in magpie) via magpie",
		"GPT-6 Luna · Copilot via magpie",
	} {
		e := got.Models[i]
		if e["display_name"] != "GPT-6 Luna · C" || e["description"] != want {
			t.Errorf("%v: %q, %q; want %q", e["slug"], e["display_name"], e["description"], want)
		}
		delete(e, "display_name")
		if b, _ := json.Marshal(e); strings.Contains(string(b), "Luna · C\"") || strings.Contains(string(b), "Luna · C ") {
			t.Errorf("more than the picker's name has it: %s", b)
		}
	}
}
