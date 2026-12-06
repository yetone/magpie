package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// mcodeCompat is a model's compat in magpie's entry of path, as MiniMax
// Code reads it (custom_provider.<key>.models.<id>.compat).
func mcodeCompat(t *testing.T, path string) (api string, compat map[string]map[string]any, raw string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		CustomProvider map[string]struct {
			API    string
			Models map[string]struct {
				Compat map[string]any
			}
		} `yaml:"custom_provider"`
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	compat = map[string]map[string]any{}
	for k, m := range c.CustomProvider["magpie"].Models {
		compat[k] = m.Compat
	}
	return c.CustomProvider["magpie"].API, compat, string(b)
}

// uk.jent on Discord: the gateway's thinking blocks for a model that isn't
// Claude carry an empty signature, and MiniMax Code (@minimax-ai/code 0.8.4,
// hXc) sends such a block back as text unless the model's
// compat.allowEmptySignature is true, so the model read its own reasoning
// as what it had said. Every model magpie writes allows it, over Anthropic
// messages; an api the user put on magpie's entry that the gateway serves,
// and a compat value they set, stay through a rewrite.
func TestMiniMaxCodeEmptySignature(t *testing.T) {
	home, path := miniMaxHome(t)
	a := miniMax(home)
	if err := a.Field("model").Set("magpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	api, compat, raw := mcodeCompat(t, path)
	if api != "anthropic-messages" || len(compat) != 2 {
		t.Fatalf("magpie's entry:\n%s", raw)
	}
	for k, c := range compat {
		if c["allowEmptySignature"] != true {
			t.Fatalf("%s lacks compat.allowEmptySignature:\n%s", k, raw)
		}
	}

	// the user picks Chat Completions for magpie's entry, turns the empty
	// signature off on one model and adds a compat key of their own
	raw = strings.Replace(raw, "api: anthropic-messages", "api: openai-completions # mine", 1)
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	mp := yamlGet(yamlGet(yamlGet(doc.Content[0], "custom_provider"), "magpie"), "models")
	c := yamlMap(yamlGet(mp, "think~deep"), "compat")
	yamlSet(c, "allowEmptySignature", false)
	yamlSet(c, "supportsDeveloperRole", false)
	b, _ := yaml.Marshal(&doc)
	os.WriteFile(path, b, 0o644)

	// a catalog change makes Sync write the entry again
	if err := provider.Save(provider.Provider{ID: "think", Name: "Think", Chat: "https://example.test/v1", Key: "k",
		Models: []string{"deep", "v1.5-flash", "v2"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	api, compat, raw = mcodeCompat(t, path)
	if api != "openai-completions" || !strings.Contains(raw, "# mine") {
		t.Fatalf("the user's api went:\n%s", raw)
	}
	if d := compat["think~deep"]; d["allowEmptySignature"] != false || d["supportsDeveloperRole"] != false {
		t.Fatalf("the user's compat went:\n%s", raw)
	}
	if compat["think~v2"]["allowEmptySignature"] != true || compat["think~v1.5-flash"]["allowEmptySignature"] != true {
		t.Fatalf("a model without the user's value lacks it:\n%s", raw)
	}

	// an api the gateway doesn't serve at its baseURL goes back
	for _, bad := range []string{"openai-codex-responses", "nonsense"} {
		os.WriteFile(path, []byte(strings.Replace(raw, "api: openai-completions # mine", "api: "+bad, 1)), 0o644)
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if api, _, got := mcodeCompat(t, path); api != "anthropic-messages" {
			t.Fatalf("%s stayed:\n%s", bad, got)
		}
	}
}
