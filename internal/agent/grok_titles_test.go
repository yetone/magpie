package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// grokTitlesHome is a home with Grok Build's config and a provider of two
// models on magpie.
func grokTitlesHome(t *testing.T, config string) (*Agent, func() map[string]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("GROK_HOME", filepath.Join(home, "grok"))
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "grok", "config.toml")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if config != "" {
		os.WriteFile(path, []byte(config), 0o644)
	}
	models := func() map[string]string {
		t.Helper()
		m, err := edit.GetTOMLTable(path, "models")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	return grok(home), models
}

// Grok Build asks its session_summary model (grok-4.6 unless set) for each
// session's title at the endpoint of the model the session runs, so on
// magpie's gateway: a pick of one model showed another on the Routing page
// (ShuShu on Discord). The title follows the pick while it is magpie's.
func TestGrokTitlesWithThePickedModel(t *testing.T) {
	a, models := grokTitlesHome(t, "[models]\ndefault = \"grok-4.6\"\n")
	f := a.Field("model")
	if err := f.Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if got := models()["session_summary"]; got != "magpie/deepseek/pro" {
		t.Fatalf("session_summary after a pick: %q", got)
	}
	if err := f.Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	if got := models()["session_summary"]; got != "magpie/deepseek/flash" {
		t.Fatalf("session_summary after another pick: %q", got)
	}

	// picked in Grok itself: the next sync follows the default
	if err := edit.SetTOMLKey(a.Path, "models", "default", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := models()["session_summary"]; got != "magpie/deepseek/pro" {
		t.Fatalf("session_summary after a sync: %q", got)
	}

	// a model of Grok's own: Grok titles as it would without magpie
	if err := f.Set("grok-4.6"); err != nil {
		t.Fatal(err)
	}
	if got, ok := models()["session_summary"]; ok {
		t.Fatalf("session_summary on Grok's own model: %q", got)
	}
	if err := f.Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if got, ok := models()["session_summary"]; ok {
		t.Fatalf("session_summary after clearing the pick: %q", got)
	}
}

// A session_summary the user set themselves is theirs: no pick, sync or
// clear writes over it or takes it out, also one naming a model of
// magpie's.
func TestGrokKeepsTheUsersTitleModel(t *testing.T) {
	for _, own := range []string{"grok-4.6-mini", "magpie/deepseek/flash"} {
		t.Run(own, func(t *testing.T) {
			a, models := grokTitlesHome(t, "[models]\ndefault = \"grok-4.6\"\nsession_summary = \""+own+"\"\n")
			f := a.Field("model")
			for _, v := range []string{"magpie/deepseek/pro", "grok-4.6", "magpie/deepseek/pro", ""} {
				if err := f.Set(v); err != nil {
					t.Fatal(err)
				}
				if v != "" {
					if err := a.Sync(); err != nil {
						t.Fatal(err)
					}
				}
				if got := models()["session_summary"]; got != own {
					t.Fatalf("after %q: session_summary %q, want the user's %q", v, got, own)
				}
			}
		})
	}
}

// One the user changes by hand after magpie wrote it is theirs from then on.
func TestGrokKeepsATitleModelChangedByHand(t *testing.T) {
	a, models := grokTitlesHome(t, "")
	f := a.Field("model")
	if err := f.Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetTOMLKey(a.Path, "models", "session_summary", "grok-4.6-mini"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"magpie/deepseek/flash", ""} {
		if err := f.Set(v); err != nil {
			t.Fatal(err)
		}
		if got := models()["session_summary"]; got != "grok-4.6-mini" {
			t.Fatalf("after %q: session_summary %q", v, got)
		}
	}
}
