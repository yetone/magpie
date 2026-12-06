package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

func TestOmpModelsCarryImageCountBudget(t *testing.T) {
	syncHome(t)
	for _, p := range []provider.Provider{
		{ID: "caps", Name: "Caps", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"wide", "tight"}, MaxImages: map[string]int{"*": 9, "tight": 4}},
		{ID: "open", Name: "Open", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"plain"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "mixed", Name: "Mixed", Members: []string{"caps/wide", "caps/tight", "open/plain"}},
		{ID: "unknown", Name: "Unknown", Members: []string{"open/plain"}},
		{ID: "nested", Name: "Nested", Members: []string{"group/mixed", "group/unknown"}},
		{ID: "off", Name: "Off", Members: []string{"caps/wide", "caps/tight"}, Off: []string{"caps/tight"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}

	for _, version := range []string{"18.11.3", "19.4.0"} {
		got := ompImageCountBudgets(t, version)
		for id, want := range map[string]any{
			"caps/wide":     9,
			"caps/tight":    4,
			"open/plain":    nil,
			"group/mixed":   4,
			"group/unknown": nil,
			"group/nested":  4,
			"group/off":     9,
		} {
			if got[id] != want {
				t.Errorf("omp %s model %s: imageCountBudget %v, want %v", version, id, got[id], want)
			}
		}
	}

	for _, version := range []string{"", "18.11.2"} {
		for id, got := range ompImageCountBudgets(t, version) {
			if got != nil {
				t.Errorf("omp %q model %s: imageCountBudget %v before schema support", version, id, got)
			}
		}
	}
}

func ompImageCountBudgets(t *testing.T, version string) map[string]any {
	t.Helper()
	b, err := yaml.Marshal(ompProviderAt("http://127.0.0.1:3425", version))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Models []map[string]any `yaml:"models"`
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, m := range f.Models {
		id, _ := m["id"].(string)
		out[id] = m["imageCountBudget"]
	}
	return out
}
