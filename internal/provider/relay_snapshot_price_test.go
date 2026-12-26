package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// A relay that serves DeepSeek's V4.1 Flash under the id the maker's
// canonical_model_id gives it, with a snapshot date on it in models.dev
// (deepseek-flash is deepseek/deepseek-v4.1-flash-1017), is priced at
// DeepSeek's list price: the Open Design plugin's deepseek-v4.1-flash showed
// no estimated cost (Winnie7572 on X). The ids are those the plugin lists
// (packages/opendesign models.mjs); testdata is models.dev's entries for them,
// as read 2026-11-13.
func TestRelayDeepSeekSnapshotCanonicalPriced(t *testing.T) {
	claudeHome(t)
	b, err := os.ReadFile("testdata/models_dev_opendesign.json")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), b, 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	for _, c := range []struct {
		model       string
		input, outp float64
	}{
		{"deepseek-v4.1-flash", 0.15, 0.6},
		{"deepseek-v4-flash", 0.15, 0.6},
		{"deepseek-v4-flash-vision-exp", 0.15, 0.6},
		{"deepseek-v4-pro", 0.66, 1.98},
	} {
		pr, ok := EffectivePrice("opendesign", c.model)
		if !ok || pr.Input != c.input || pr.Output != c.outp {
			t.Errorf("opendesign/%s: %+v, %v; want DeepSeek's $%v/$%v", c.model, pr, ok, c.input, c.outp)
		}
	}
	// another vendor's id that only looks alike stays unpriced
	for _, m := range []string{"deepseek-v4.1-flash-0000", "other-v4.1-flash", "deepseek-v4.1-flash-turbo"} {
		if pr, ok := EffectivePrice("opendesign", m); ok {
			t.Errorf("opendesign/%s priced %+v", m, pr)
		}
	}
}

// Open Design's deepseek-v4.1-flash-eco is DeepSeek V4.1 Flash on its eco
// schedule, the same weights, so its estimated cost is V4.1 Flash's (#6352,
// Winnie7572 on X). Only on the Open Design plugin: the id elsewhere, or
// any other -eco id, stays unpriced.
func TestOpenDesignEcoPricedAsFlash(t *testing.T) {
	claudeHome(t)
	b, err := os.ReadFile("testdata/models_dev_opendesign.json")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), b, 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	od := Provider{ID: "opendesign", Name: "Open Design", Account: &Account{plugin: &plugin.Provider{ID: "opendesign"}}}
	flash, ok := od.ListPrice("deepseek-v4.1-flash")
	if !ok || flash.Input != 0.15 || flash.Output != 0.6 || flash.CacheRead != 0.003 {
		t.Fatalf("opendesign deepseek-v4.1-flash: %+v %v", flash, ok)
	}
	for _, m := range []string{"deepseek-v4.1-flash-eco", "DeepSeek-V4.1-Flash-Eco", "opendesign/deepseek-v4.1-flash-eco"} {
		if pr, ok := od.ListPrice(m); !ok || pr.Input != flash.Input || pr.Output != flash.Output || pr.CacheRead != flash.CacheRead {
			t.Errorf("opendesign %s: %+v %v; want V4.1 Flash's %+v", m, pr, ok, flash)
		}
	}
	if pr, ok := od.ListPrice("deepseek-v4-pro-eco"); ok {
		t.Errorf("opendesign deepseek-v4-pro-eco priced %+v", pr)
	}
	// no other vendor's id changes
	for _, p := range []Provider{
		{ID: "relay", Chat: "https://relay.example/v1"},
		{ID: "opendesign"},
		{ID: "other", Account: &Account{plugin: &plugin.Provider{ID: "other"}}},
	} {
		if pr, ok := p.ListPrice("deepseek-v4.1-flash-eco"); ok {
			t.Errorf("%s deepseek-v4.1-flash-eco priced %+v", p.ID, pr)
		}
	}
}

// Lstions's settings (#8962): Open Design's deepseek-v4.1-flash-eco listed
// as deepseek-v4.1-flash, and each id said to be the same as a V4.1 Flash.
// -eco is priced as the plugin's own deepseek-v4.1-flash
// (openDesignSamePrice), and that id was read as the one -eco is listed
// by, so as -eco again, until the stack ran out: magpie crashed each time
// it priced the provider's models. Either id is V4.1 Flash's price.
func TestOpenDesignEcoListedAsFlashPriced(t *testing.T) {
	if !onSmallStack(t) {
		return
	}
	claudeHome(t)
	b, err := os.ReadFile("testdata/models_dev_opendesign.json")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), b, 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	s := settings.Load()
	s.ModelIDs = map[string]string{"opendesign/deepseek-v4.1-flash": "deepseek-v4.1-flash-eco"}
	s.ModelSameAs = map[string]string{
		"opendesign/deepseek-v4.1-flash":     "deepseek-ai/deepseek-v4.1-flash-1017",
		"opendesign/deepseek-v4.1-flash-eco": "deepseek-v4.1-flash",
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	od := Provider{ID: "opendesign", Name: "Open Design", Account: &Account{plugin: &plugin.Provider{ID: "opendesign"}}}
	for _, m := range []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash-eco"} {
		if pr, ok := od.ListPrice(m); !ok || pr.Input != 0.15 || pr.Output != 0.6 || pr.CacheRead != 0.003 {
			t.Errorf("opendesign %s: %+v %v; want V4.1 Flash's $0.15/$0.6/$0.003", m, pr, ok)
		}
		// as the Providers page prices it
		if pr, listed, _ := od.Pricer().Prices(&s, m); !listed || pr.Input != 0.15 || pr.Output != 0.6 {
			t.Errorf("Providers page: opendesign %s: %+v %v; want V4.1 Flash's $0.15/$0.6", m, pr, listed)
		}
	}
}
