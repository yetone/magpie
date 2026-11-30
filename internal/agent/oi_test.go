package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

func TestOi(t *testing.T) {
	home, _ := museHome(t)
	cfg := filepath.Join(home, ".config")
	path := filepath.Join(cfg, "oi", "config.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	// a user's own: a provider of theirs, one of their own named magpie,
	// their model and a setting
	orig := `{
  "model": "anthropic/claude-sonnet-5-5",
  "providers": {
    "my-vllm": {"api": "openai-completions", "base_url": "http://gpu:8000/v1", "api_key": {"env": "VLLM_KEY"}, "models": {"qwen3-coder": {}}},
    "magpie": {"base_url": "http://mine:9000/v1", "models": {"x": {}}}
  },
  "permission_mode": "auto"
}
`
	os.WriteFile(path, []byte(orig), 0o644)
	read := func() map[string]any {
		t.Helper()
		var m map[string]any
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return m
	}
	var want map[string]any
	json.Unmarshal([]byte(orig), &want)

	a := oi(cfg)
	if a.Path != path {
		t.Fatalf("path: %s", a.Path)
	}
	f := a.Field("model")
	if f.Get() != "anthropic/claude-sonnet-5-5" || a.Check() != "" {
		t.Fatalf("own: %q %q", f.Get(), a.Check())
	}
	var vals []string
	for _, o := range f.Options(a.Values()) {
		vals = append(vals, o.Value)
	}
	if !strings.Contains(strings.Join(vals, " "), "anthropic/claude-sonnet-5-5 magpie/deepseek/pro") {
		t.Fatalf("options: %v", vals)
	}

	for range 2 { // twice: the user's model and entry stashed once
		if err := f.Set("magpie/deepseek/pro"); err != nil {
			t.Fatal(err)
		}
	}
	m := read()
	ps := m["providers"].(map[string]any)
	mine := ps["magpie"].(map[string]any)
	if !reflect.DeepEqual(ps["my-vllm"], want["providers"].(map[string]any)["my-vllm"]) ||
		mine["api"] != "openai-completions" || mine["base_url"] != gateway.URL()+"/v1" || mine["api_key"] != nil {
		t.Fatalf("providers: %v", ps)
	}
	if ms := mine["models"].(map[string]any); len(ms) != 2 || ms["deepseek/pro"] == nil || ms["deepseek/flash"] == nil {
		t.Fatalf("models: %v", ms)
	}
	if m["model"] != "magpie/deepseek/pro" || m["permission_mode"] != "auto" {
		t.Fatalf("set: %v", m)
	}
	if f.Get() != "magpie/deepseek/pro" || a.Check() != "" {
		t.Fatalf("on: %q %q", f.Get(), a.Check())
	}

	// magpie's provider pointed elsewhere
	b, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(b), gateway.URL()+"/v1", "http://elsewhere/v1", 1)), 0o644)
	if !strings.Contains(a.Check(), "http://elsewhere/v1") {
		t.Fatalf("check: %q", a.Check())
	}
	// a sync brings it back, and keeps a key the user added to the entry
	if err := edit.SetJSON(path, edit.KV{Path: "providers.magpie.headers", Value: map[string]string{"X-Team": "a"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	mine = read()["providers"].(map[string]any)["magpie"].(map[string]any)
	if mine["base_url"] != gateway.URL()+"/v1" || mine["headers"] == nil || a.Check() != "" {
		t.Fatalf("sync: %v %q", mine, a.Check())
	}
	os.WriteFile(path, b, 0o644)

	// stepping out puts back what the user had
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if m := read(); !reflect.DeepEqual(m, want) {
		t.Fatalf("restore: %v", m)
	}

	// a model of the user's own steps magpie out too
	if err := f.Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set("openai/gpt-6.2-sol"); err != nil {
		t.Fatal(err)
	}
	if m := read(); m["model"] != "openai/gpt-6.2-sol" || !reflect.DeepEqual(m["providers"], want["providers"]) {
		t.Fatalf("own model: %v", m)
	}

	// a file magpie made goes again
	os.Remove(path)
	if err := f.Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	if m := read(); m["model"] != "magpie/deepseek/flash" {
		t.Fatalf("new: %v", m)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		b, _ := os.ReadFile(path)
		t.Fatalf("made file left: %s", b)
	}
}

// oi reads a config model's window and reply limit from its config.json
// alone, and serves one without them as 128000 and 16384 (catalog.zig
// applyConfig), so magpie writes each model's own; one that takes images
// or thinks says so.
func TestOiModelLimits(t *testing.T) {
	home, _ := museHome(t)
	cfg := filepath.Join(home, ".config")
	if err := catalog.SaveLive("deepseek", "https://api.deepseek.com/v1", []catalog.Model{
		{ID: "pro", Context: 1048576, Output: 393216, Reasoning: true, Images: true},
		{ID: "flash", Context: 1000000},
	}); err != nil {
		t.Fatal(err)
	}
	if err := oi(cfg).Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(cfg, "oi", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var written struct {
		Providers struct {
			Magpie struct {
				Models map[string]map[string]any `json:"models"`
			} `json:"magpie"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(b, &written); err != nil {
		t.Fatal(err)
	}
	pro, flash := written.Providers.Magpie.Models["deepseek/pro"], written.Providers.Magpie.Models["deepseek/flash"]
	if pro["context"] != float64(1048576) || pro["max_output"] != float64(393216) || pro["reasoning"] != true || pro["images"] != true {
		t.Fatalf("pro: %v", pro)
	}
	if flash["context"] != float64(1000000) || flash["max_output"] != nil || flash["reasoning"] != nil {
		t.Fatalf("flash: %v", flash)
	}
}
