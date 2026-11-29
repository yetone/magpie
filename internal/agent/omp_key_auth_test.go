package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// A keyed provider must choose API-key auth explicitly: omp's custom
// anthropic-messages models otherwise force OAuth request shaping (#6943).
func TestOmpKeyAuthSurvivesSync(t *testing.T) {
	home := piExtensionHome(t)
	was := ompVersion
	ompVersion = func() string { return "18.20.3" }
	t.Cleanup(func() { ompVersion = was })
	if err := provider.Save(provider.Provider{
		ID: "anth", Name: "Anth", Key: "k", Anthropic: "http://127.0.0.1:9",
		Models: []string{"claude-opus-5-5"},
	}); err != nil {
		t.Fatal(err)
	}
	a := omp(home)
	if err := a.Field("model").Set("magpie/anth/claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".omp", "agent", "models.yml")
	check := func(when string) {
		t.Helper()
		var f struct {
			Providers map[string]ompProviderEntry `yaml:"providers"`
		}
		if err := yaml.Unmarshal([]byte(readFile(path)), &f); err != nil {
			t.Fatal(err)
		}
		e := f.Providers[magpieID]
		if e.Auth != "apiKey" || e.APIKey != "magpie" {
			t.Errorf("%s: auth %q, apiKey %q: want explicit API-key authentication", when, e.Auth, e.APIKey)
		}
		for _, m := range e.Models {
			if m.ID == "anth/claude-opus-5-5" && m.API == "anthropic-messages" {
				return
			}
		}
		t.Errorf("%s: native Anthropic model missing from models.yml", when)
	}
	check("connect")
	// A configuration written before #6943 has no auth field; syncing it
	// repairs the provider as well as a newly connected one.
	if err := edit.SetYAML(path, edit.KV{Path: "providers.magpie.auth", Value: nil}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	check("sync")
}
