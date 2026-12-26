package provider

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// deepSeekListed writes models.dev's DeepSeek, as read 2026-11-13, its V4.1
// Flash said to be the snapshot of the date given.
func deepSeekListed(t *testing.T, date string) {
	t.Helper()
	b, err := os.ReadFile("testdata/models_dev_opendesign.json")
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("deepseek-v4.1-flash-1017")); n != 3 {
		t.Fatalf("testdata names V4.1 Flash's snapshot %d times", n)
	}
	b = bytes.ReplaceAll(b, []byte("deepseek-v4.1-flash-1017"), []byte("deepseek-v4.1-flash-"+date))
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

func openDesign() Provider {
	return Provider{ID: "opendesign", Name: "Open Design", Account: &Account{plugin: &plugin.Provider{ID: "opendesign"}}}
}

// A dated DeepSeek model models.dev doesn't name yet costs what DeepSeek
// asks for the model: Open Design served deepseek-v4.1-flash-1214 and its
// -eco from the day DeepSeek put it out, and every call to either showed no
// price (gaubeebangeel on X), as at a relay and in an agent's own session
// file. The same once models.dev says V4.1 Flash is that snapshot.
func TestDatedDeepSeekPricedAsItsModel(t *testing.T) {
	for _, listed := range []string{"1017", "1214"} {
		t.Run("models.dev names "+listed, func(t *testing.T) {
			claudeHome(t)
			deepSeekListed(t, listed)
			relay := Provider{ID: "relay", Chat: "https://relay.example/v1"}
			flash, pro := [3]float64{0.15, 0.6, 0.003}, [3]float64{0.66, 1.98, 0.022}
			for _, c := range []struct {
				p     Provider
				model string
				want  [3]float64
			}{
				{openDesign(), "deepseek-v4.1-flash-eco-1214", flash},
				{openDesign(), "DeepSeek-V4.1-Flash-Eco-1214", flash},
				{openDesign(), "opendesign/deepseek-v4.1-flash-eco-261214", flash},
				{openDesign(), "deepseek-v4.1-flash-1214", flash},
				{relay, "deepseek-v4.1-flash-1214", flash},
				{relay, "deepseek/deepseek-v4.1-flash-1220", flash},
				{relay, "deepseek-v4.1-flash-261214", flash},
				{relay, "deepseek-v4.1-flash-20261214", flash},
				{relay, "deepseek-v4.1-flash-2026-12-14", flash},
				{relay, "deepseek-v4-pro-1214", pro},
				{Provider{ID: "gone"}, "deepseek-v4.1-flash-1214", flash},
			} {
				pr, ok := c.p.ListPrice(c.model)
				if got := [3]float64{pr.Input, pr.Output, pr.CacheRead}; !ok || got != c.want {
					t.Errorf("%s %s: %v, %v; want %v", c.p.ID, c.model, got, ok, c.want)
				}
				if c.p.PricedFree(settings.Ref(), c.model) {
					t.Errorf("%s %s: free", c.p.ID, c.model)
				}
			}
			for _, m := range []string{"deepseek-v4.1-flash-1214", "deepseek-v4.1-flash-1220"} {
				pr, ok := MakerPrice(m)
				if !ok || pr.Input != 0.15 || pr.Output != 0.6 {
					t.Errorf("MakerPrice %s: %+v, %v; want DeepSeek's $0.15/$0.6", m, pr, ok)
				}
				// DeepSeek's price, so doubled in DeepSeek's peak hours
				if k := MakerPeak(m, pr); k != catalog.PeakDeepSeek {
					t.Errorf("MakerPeak %s: %q", m, k)
				}
				if pr, ok := EffectivePrice(SessionFileProvider, m); !ok || pr.Input != 0.15 || pr.Peak != catalog.PeakDeepSeek {
					t.Errorf("a session file's %s: %+v, %v; want $0.15 with DeepSeek's peak", m, pr, ok)
				}
			}
			// the Usage page says which model a call was priced as
			if n := PricedName("deepseek-v4.1-flash-1220"); n != "deepseek-v4.1-flash" {
				t.Errorf("deepseek-v4.1-flash-1220 said to be priced as %s", n)
			}
		})
	}
}

// Only a date there is, and only on a model DeepSeek sells by the name
// before it: another word after a model's name is another model, whose price
// nobody has said. -eco is V4.1 Flash on Open Design alone, and no other
// vendor's snapshot is priced by a name without its date.
func TestNotADatedDeepSeek(t *testing.T) {
	claudeHome(t)
	deepSeekListed(t, "1017")
	ps := []Provider{openDesign(), {ID: "relay", Chat: "https://relay.example/v1"}}
	for _, m := range []string{
		"deepseek-v4.1-flash-0000", "deepseek-v4.1-flash-0231", "deepseek-v4.1-flash-1299", "deepseek-v4.1-flash-261301",
		"deepseek-v4.1-flash-991214", "deepseek-v4.1-flash-1214-turbo", "deepseek-v4.1-flash1214",
		"deepseek-v4.1-flash-turbo", "deepseek-v4.1-flash-exp", "deepseek-v4.1-flash-turbo-1214", "deepseek-v4.1-flash-exp-1214",
		"deepseek-v4-pro-eco", "deepseek-v4-pro-eco-1214", "deepseek-v9-1214",
		"other-v4.1-flash-1214", "kimi-k3-1214", "claude-sonnet-5-5-1214", "mimo-v2.6-pro-1214",
	} {
		for _, p := range ps {
			if pr, ok := p.ListPrice(m); ok {
				t.Errorf("%s %s priced %+v", p.ID, m, pr)
			}
		}
		if pr, ok := MakerPrice(m); ok {
			t.Errorf("MakerPrice %s: %+v", m, pr)
		}
	}
	for _, m := range []string{"deepseek-v4.1-flash-eco-1214", "deepseek-v4.1-flash-eco-0000"} {
		for _, p := range []Provider{ps[1], {ID: "opendesign"}, {ID: "other", Account: &Account{plugin: &plugin.Provider{ID: "other"}}}} {
			if pr, ok := p.ListPrice(m); ok {
				t.Errorf("%s %s priced %+v", p.ID, m, pr)
			}
		}
	}
	if pr, ok := ps[0].ListPrice("deepseek-v4.1-flash-eco-0000"); ok {
		t.Errorf("opendesign -eco-0000 priced %+v", pr)
	}
}

// A dated model's undated name is the last thing gone by: what a list says of
// the snapshot itself, what the plugin asks for it, a price the user typed
// and the model the user said it is the same as each come first.
func TestDatedDeepSeekPricedLast(t *testing.T) {
	claudeHome(t)
	b := []byte(`{"deepseek": {"models": {
	  "deepseek-v4.1-flash": {"id": "deepseek-v4.1-flash", "cost": {"input": 0.15, "output": 0.6}},
	  "deepseek-v4.1-flash-1201": {"id": "deepseek-v4.1-flash-1201", "cost": {"input": 0.2, "output": 0.8}},
	  "deepseek-v4-pro": {"id": "deepseek-v4-pro", "cost": {"input": 0.66, "output": 1.98}}}}}`)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), b, 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	od := openDesign()
	const spec = "@magpie-community/opencode-opendesign-auth"
	os.MkdirAll(settings.Dir(), 0o700)
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[{"spec":"`+spec+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{ID: "opendesign", Spec: spec, Name: "Open Design",
		Models: listedModels(t, `[{"id": "deepseek-v4.1-flash-1212", "cost": {"input": 5, "output": 6}}, {"id": "deepseek-v4.1-flash-1214"}]`)}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	is := func(what string, pr catalog.Price, ok bool, in float64) {
		t.Helper()
		if !ok || pr.Input != in {
			t.Errorf("%s: %+v, %v; want $%v", what, pr, ok, in)
		}
	}
	pr, ok := od.ListPrice("deepseek-v4.1-flash-1201")
	is("the snapshot's own price", pr, ok, 0.2)
	pr, ok = od.ListPrice("deepseek-v4.1-flash-eco-1201")
	is("-eco of a snapshot with a price of its own", pr, ok, 0.2)
	pr, ok = od.ListPrice("deepseek-v4.1-flash-1212")
	is("the plugin's own price", pr, ok, 5)
	pr, ok = od.ListPrice("deepseek-v4.1-flash-1214")
	is("a snapshot nothing prices", pr, ok, 0.15)

	const m = "deepseek-v4.1-flash-1214"
	relay := Provider{ID: "relay", Chat: "https://relay.example/v1"}
	s := settings.Load()
	s.ModelSameAs = map[string]string{"relay/" + m: "deepseek-v4-pro", "gone/" + m: "deepseek-v4-pro"}
	for _, known := range []bool{true, false} {
		p := relay
		if !known {
			p = Provider{ID: "gone"}
		}
		pr, ok = tariffOf(&s, p, known, m)
		is(p.ID+": the model the user said it is the same as", pr, ok, 0.66)
		pr, ok = SaidBeforeDated(&s, p.ID, m)
		is(p.ID+": SaidBeforeDated", pr, ok, 0.66)
		pr, ok = tariffOf(&s, Provider{ID: "another"}, known, m)
		is("another provider's, of which the user said nothing", pr, ok, 0.15)
	}
	if _, listed, _ := relay.Pricer().Prices(&s, m); listed {
		t.Error("the Providers page shows the undated name's price over the model the user said it is")
	}
	// what the user said is no reason to pass over a price a list has
	s.ModelSameAs["relay/deepseek-v4.1-flash-1201"] = "deepseek-v4-pro"
	pr, ok = tariffOf(&s, relay, true, "deepseek-v4.1-flash-1201")
	is("a listed snapshot said to be another", pr, ok, 0.2)
	if pr, ok := SaidBeforeDated(&s, "relay", "deepseek-v4.1-flash-1201"); ok {
		t.Errorf("SaidBeforeDated of a listed snapshot: %+v", pr)
	}
	nine := 9.0
	s.ModelPrices = map[string]settings.ModelPrice{"relay/" + m: {Input: &nine, Output: &nine, CacheRead: &nine, CacheWrite: &nine}}
	pr, ok = tariffOf(&s, relay, true, m)
	is("a price the user typed", pr, ok, 9)
}
