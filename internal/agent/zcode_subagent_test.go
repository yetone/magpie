package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

const zcodeOv = "builtInModelSelectionOverrides."

// zcodeStateFile is ZCode's agents-state.json beside a's config.json.
func zcodeStateFile(a *Agent) string { return filepath.Join(filepath.Dir(a.Path), "agents-state.json") }

// The field sets both built-in subagents and puts back what was there,
// options changed in ZCode meanwhile kept (#8609).
func TestZCodeSubagentModel(t *testing.T) {
	stashHome(t)
	a := zcode(os.Getenv("HOME"))
	path := zcodeStateFile(a)
	const old = `{"providerId":"native","modelId":"old","options":{"reasoningLevel":"low"}}`
	if err := edit.SetJSON(path, edit.KV{Path: zcodeOv + "general-purpose", Value: json.RawMessage(old)}, edit.KV{Path: "builtInModelDefaultsRevision", Value: 1}); err != nil {
		t.Fatal(err)
	}
	f := a.Field("subagent")
	if f == nil {
		t.Fatal("ZCode has no subagent model field")
	}
	if err := a.Apply("provider", "magpie"); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"group/glm", "deepseek/pro"} {
		if err := a.Apply("subagent", model); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"general-purpose", "Explore"} {
			p, _ := edit.GetJSON(path, zcodeOv+name+".providerId")
			m, _ := edit.GetJSON(path, zcodeOv+name+".modelId")
			if p != "magpie" || m != model || f.Get() != model {
				t.Fatalf("%s: provider %q, model %q, field %q", name, p, m, f.Get())
			}
		}
		if v, _ := edit.GetJSON(path, zcodeOv+"general-purpose.options.reasoningLevel"); v != "low" {
			t.Errorf("setting the model dropped the role's reasoning level: %q", v)
		}
	}
	if err := edit.SetJSON(path, edit.KV{Path: zcodeOv + "general-purpose.options.reasoningLevel", Value: "high"}, edit.KV{Path: zcodeOv + "Explore.options.reasoningLevel", Value: "max"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("subagent", ""); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"general-purpose.providerId": "native", "general-purpose.modelId": "old", "general-purpose.options.reasoningLevel": "high"} {
		if v, _ := edit.GetJSON(path, zcodeOv+key); v != want {
			t.Errorf("%s restored to %q, want %q", key, v, want)
		}
	}
	// Explore had no override: one left with options alone and no model
	// isn't one ZCode's schema takes
	if v, ok := edit.GetJSONRaw(path, zcodeOv+"Explore"); ok || f.Get() != "" {
		t.Errorf("clearing the field left Explore %s, field %q", v, f.Get())
	}
	if err := a.Apply("subagent", "group/glm"); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, zcodeOv+"general-purpose.modelId"); v != "old" {
		t.Errorf("disconnect left general-purpose on %q", v)
	}
	if _, ok := edit.GetJSON(path, zcodeOv+"Explore"); ok {
		t.Error("disconnect left magpie's Explore override")
	}
}

// magpie's provider removed in ZCode itself leaves its subagents on the
// model picked for them. That model isn't a connection: the switch says
// off, and turning it on gives ZCode magpie's provider again.
func TestZCodeSubagentAloneIsNotOnMagpie(t *testing.T) {
	stashHome(t)
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"pro"}}); err != nil {
		t.Fatal(err)
	}
	a := zcode(os.Getenv("HOME"))
	for _, set := range [][2]string{{"provider", "magpie"}, {"subagent", "deepseek/pro"}} {
		if err := a.Apply(set[0], set[1]); err != nil {
			t.Fatal(err)
		}
	}
	if !a.Wired() {
		t.Fatal("not on magpie once connected")
	}
	if err := edit.DelJSON(a.Path, "provider."+magpieID); err != nil {
		t.Fatal(err)
	}
	if err := zcodeRules(filepath.Join(filepath.Dir(a.Path), "provider_config.json"), false, false); err != nil {
		t.Fatal(err)
	}
	if v := a.Values(); a.Wired() || v["provider"] != "" || v["subagent"] != "deepseek/pro" {
		t.Fatalf("magpie removed in ZCode: switch on %v, fields %v", a.Wired(), v)
	}
	if _, err := a.ConnectHow(); err != nil {
		t.Fatal(err)
	}
	if v := a.Values(); !a.Wired() || v["provider"] != magpieID || v["subagent"] != "deepseek/pro" {
		t.Fatalf("switched on again: switch on %v, fields %v", a.Wired(), v)
	}
}

// ZCode 4.1's own file: a role following the parent's model goes back to
// following it, a role the user picked in ZCode since stays theirs, and
// what magpie doesn't own is left as it was.
func TestZCodeSubagentModelKeepsZCodesState(t *testing.T) {
	stashHome(t)
	a := zcode(os.Getenv("HOME"))
	path := zcodeStateFile(a)
	const was = `{
  "builtInModelDefaultsRevision": 1,
  "builtInModelSelectionOverrides": {},
  "builtInModelInheritParent": [
    "general-purpose"
  ],
  "pluginAgentModelSelectionOverrides": {
    "plug:reviewer": {"providerId": "native", "modelId": "glm-5"}
  },
  "disabledAgentIds": ["plug:old"]
}
`
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(was), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("provider", "magpie"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("subagent", "group/glm"); err != nil {
		t.Fatal(err)
	}
	// ZCode drops a role with an override from the list, as it does itself
	if v, _ := edit.GetJSONRaw(path, "builtInModelInheritParent"); v != "[]" {
		t.Errorf("builtInModelInheritParent while set: %s", v)
	}
	// the user picks a model of their own for Explore in ZCode
	if err := edit.SetJSON(path, edit.KV{Path: zcodeOv + "Explore", Value: json.RawMessage(`{"providerId":"native","modelId":"mine"}`)}); err != nil {
		t.Fatal(err)
	}
	if got := a.Field("subagent").Get(); got != "" {
		t.Errorf("field with Explore on the user's own model: %q", got)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, zcodeOv+"Explore.modelId"); v != "mine" {
		t.Errorf("disconnect changed the user's own Explore pick to %q", v)
	}
	if _, ok := edit.GetJSON(path, zcodeOv+"general-purpose"); ok {
		t.Error("general-purpose kept magpie's override")
	}
	raw, err := edit.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := zcodeStateOf(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Inherit, []string{"general-purpose"}) {
		t.Errorf("builtInModelInheritParent after: %v, want general-purpose back", st.Inherit)
	}
	for k, want := range map[string]string{"pluginAgentModelSelectionOverrides.plug:reviewer.modelId": "glm-5", "disabledAgentIds.0": "plug:old", "builtInModelDefaultsRevision": "1"} {
		if v, _ := edit.GetJSON(path, k); v != want {
			t.Errorf("%s: %q, want %q", k, v, want)
		}
	}
}

// With no agents-state.json yet, magpie writes the revision ZCode 4.1
// does: without it ZCode's migration empties the overrides it reads.
func TestZCodeSubagentModelWritesTheRevision(t *testing.T) {
	stashHome(t)
	a := zcode(os.Getenv("HOME"))
	path := zcodeStateFile(a)
	if err := a.Apply("provider", "magpie"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("subagent", "group/glm"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, "builtInModelDefaultsRevision"); v != "1" {
		t.Errorf("builtInModelDefaultsRevision: %q, want 1", v)
	}
	if err := a.Apply("subagent", ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := edit.GetJSONRaw(path, "builtInModelSelectionOverrides"); ok {
		t.Errorf("the overrides magpie made are left: %s", v)
	}
}

// A stash that can't be read is not taken for none: nothing is written
// over the roles, whose originals it may hold.
func TestZCodeSubagentModelUnreadableStash(t *testing.T) {
	stashHome(t)
	a := zcode(os.Getenv("HOME"))
	path := zcodeStateFile(a)
	if err := a.Apply("provider", "magpie"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("subagent", "group/glm"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stashPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := zcodeSetSubagents(path, ""); err == nil {
		t.Error("cleared the roles with the stash unreadable")
	}
	if v, _ := edit.GetJSON(path, zcodeOv+"Explore.modelId"); v != "group/glm" {
		t.Errorf("Explore after a failed clear: %q", v)
	}
}
