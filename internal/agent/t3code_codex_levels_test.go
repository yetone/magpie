package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
)

// t3CatalogLevels is the supported_reasoning_levels the catalog magpie
// writes for T3 Code's Codex instance lists the model slug at.
func t3CatalogLevels(t *testing.T, path, slug string) []string {
	t.Helper()
	var list struct {
		Models []struct {
			Slug   string `json:"slug"`
			Levels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	b, err := os.ReadFile(t3CodexCatalog(path))
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatalf("catalog: %v\n%s", err, b)
	}
	for _, m := range list.Models {
		if m.Slug == slug {
			out := []string{}
			for _, l := range m.Levels {
				out = append(out, l.Effort)
			}
			return out
		}
	}
	t.Fatalf("catalog lacks %s:\n%s", slug, b)
	return nil
}

// dechaosong (#11036): T3 Code's model picker offered codex/gpt-6.3-astra
// five levels, low to max, without Codex's own Ultra and Persistent, while
// `magpie model efforts` named all seven. The catalog magpie writes for T3
// Code's Codex instance was built from magpieModels("t3code"), the levels
// an agent's lists offer, and where Codex's cache has no entry for the
// model, the entry magpie makes lists what is left. The catalog runs Codex
// itself, so it reads the levels Codex's own lists offer
// (codexCatalogModels), as magpie's own list does; T3's visibility
// settings still decide which models are in it. The Claude Code instance's
// custom models keep naming the levels an API takes.
func TestT3CodeCodexCatalogOffersCodexLevels(t *testing.T) {
	home := syncHome(t)
	// models.dev knows the Astra's own levels: a relay serving it on
	// Responses offers Codex's Ultra and Persistent beside them
	// (withUltra, withPersistent)
	if err := os.WriteFile(catalog.CachePath(), []byte(
		`{"openai":{"models":{"gpt-6.3-astra":{"id":"gpt-6.3-astra","reasoning_options":[{"type":"effort","values":["low","medium","high","xhigh","max"]}]}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	if err := provider.Save(provider.Provider{ID: "resp", Name: "Resp", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-6.3-astra"}}); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(home, `T3 user's $b`)
	t.Setenv("T3CODE_HOME", base)
	path := filepath.Join(base, "userdata", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	a := t3code(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	// the catalog runs Codex, and Codex's own lists offer Ultra and
	// Persistent: all seven levels, as `magpie model efforts` names them
	got := t3CatalogLevels(t, path, "resp/gpt-6.3-astra")
	want := []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
	if !slices.Equal(got, want) {
		t.Errorf("catalog levels of resp/gpt-6.3-astra:\n got %v\nwant %v", got, want)
	}

	// the Claude Code instance magpie writes beside it names the levels an
	// API takes: Codex's own levels stay out of what T3 is given, the
	// instance's settings never say them
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, level := range []string{"ultra", provider.PersistentEffort} {
		if strings.Contains(s, "\""+level+"\"") {
			t.Errorf("T3's settings name Codex's own level %s to the Claude Code instance:\n%s", level, s)
		}
	}
}

// Where Codex's cache has an entry for the model, the catalog magpie
// writes takes it as it is: all seven levels of its own, whatever the
// agent's lists offer (#11036's cache-filled case, as dechaosong saw).
func TestCodexCatalogCacheEntryKeepsCodexLevels(t *testing.T) {
	home := syncHome(t)
	dir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// the entry magpie makes where the cache lacks one would list the five
	// an agent's lists offer; the cache's own entry is handed on as it is.
	// Every level of Codex's own cache says a description beside the effort
	// (readsLevels)
	cache := `{"etag":"","models":[{"slug":"gpt-6.3-astra","display_name":"GPT-6.3 Astra","supported_reasoning_levels":[{"effort":"low","description":"Low"},{"effort":"medium","description":"Medium"},{"effort":"high","description":"High"},{"effort":"xhigh","description":"Extra High"},{"effort":"max","description":"Maximum"},{"effort":"ultra","description":"Ultra"},{"effort":"persistent","description":"Persistent"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	ms := []catalog.Model{{ID: "codex/gpt-6.3-astra", Efforts: []string{"low", "medium", "high", "xhigh", "max"}}}
	var out struct {
		Models []struct {
			Slug   string `json:"slug"`
			Levels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(codexcat.CatalogAt(ms, ""), &out); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range out.Models {
		if m.Slug == "codex/gpt-6.3-astra" {
			for _, l := range m.Levels {
				got = append(got, l.Effort)
			}
		}
	}
	want := []string{"low", "medium", "high", "xhigh", "max", "ultra", "persistent"}
	if !slices.Equal(got, want) {
		t.Errorf("cache entry's levels:\n got %v\nwant %v", got, want)
	}
}
