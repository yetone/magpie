package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// subqIDs are the models SubQ's own API lists (GET
// https://api.subq.ai/v1/models, read 2026-12-23), none with a price.
var subqIDs = []string{"subq-savant-1.4", "subq-savant-latest", "subq-snap-1.1", "subq-snap-1.2",
	"subq-snap-latest", "subq-snap-1.3", "subq-savant-1.5", "subq-snap-preview"}

// jimlee0824v2 on X: SubQ's models had no price, so the price dialog
// showed empty fields and Usage counted their calls at nothing. models.dev
// (testdata/modelsdev-subq-2026-12-23.json, its entries with a subq model,
// as read 12-23) lists only subq-savant-1.4 under SubQ itself, and
// subq-savant-1.5 only at resellers' promotional half price. Every SubQ
// model is now priced at SubQ's own list price for its family
// (https://subq.ai/pricing), by any spelling, from a session file, a
// custom provider at SubQ's endpoint and SubQ's plugin; a new version is
// priced with no change; a price the user set stands over it.
func TestSubQModelsPricedAtSubQsList(t *testing.T) {
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	b, err := os.ReadFile(filepath.Join("testdata", "modelsdev-subq-2026-12-23.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)

	savant := catalog.Price{Input: 0.10, Output: 0.50, CacheRead: 0.01}
	snap := catalog.Price{Input: 0.04, CacheRead: 0.04}
	family := func(id string) catalog.Price {
		if strings.Contains(strings.ToLower(id), "savant") {
			return savant
		}
		return snap
	}
	same := func(a, b catalog.Price) bool {
		return a.Input == b.Input && a.Output == b.Output && a.CacheRead == b.CacheRead && a.CacheWrite == b.CacheWrite
	}

	// a session file's model, which names no provider (Alma's, Claude
	// Code's), and the dialog's grey defaults: MakerPrice
	// and a version SubQ adds after these, and the ids as another host
	// spells them
	for _, id := range append(slices.Clone(subqIDs), "subq-savant-1.6", "subq-snap-2", "SUBQ-SAVANT-1.5", "subquadratic/subq-savant-1.5", "subq/subq-snap-1.3") {
		want := family(id)
		if pr, ok := MakerPrice(id); !ok || !same(pr, want) {
			t.Errorf("MakerPrice(%s) = %+v, %v; want %+v", id, pr, ok, want)
		}
	}
	// OpenCode Zen's free Savant is not SubQ's paid one, nor is a name that
	// only starts like SubQ's
	for _, id := range []string{"subq-savant-1.4-free", "subq-savantx-1", "subq-1p2-medium-tuned"} {
		if pr, ok := MakerPrice(id); ok && same(pr, savant) {
			t.Errorf("MakerPrice(%s) = %+v; want not SubQ's Savant price", id, pr)
		}
	}

	// the reporter's own provider at SubQ's endpoint ("SubQ PAYG")
	if err := Save(Provider{ID: "subq-payg", Name: "SubQ PAYG", Chat: "https://api.subq.ai/v1", Key: "sk-test"}); err != nil {
		t.Fatal(err)
	}
	// SubQ's plugin, signed in, listing its models as packages/subq 0.1.1
	// does: 1.4 and latest at SubQ's price, 1.5 and Snap with none
	spec := "@magpie-community/opencode-subq-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		os.MkdirAll(settings.Dir(), 0o700)
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{"subq": {"type": "api", "key": "sk-subq-1234"}})
	plugin.UseCached([]plugin.Provider{{ID: "subq", Spec: spec, Name: "SubQ",
		Methods:  []plugin.Method{{Type: "api", Label: "API key"}},
		Accounts: []plugin.Account{{Key: "subq", Type: "api"}},
		Models: listedModels(t, `[
			{"id": "subq-savant-1.4", "name": "SubQ Savant 1.4", "cost": {"input": 0.1, "output": 0.5, "cache": {"read": 0.01, "write": 0}}},
			{"id": "subq-savant-latest", "name": "SubQ Savant (latest)", "cost": {"input": 0.1, "output": 0.5, "cache": {"read": 0.01, "write": 0}}},
			{"id": "subq-savant-1.5", "name": "subq-savant-1.5"}]`),
	}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	for _, pid := range []string{"subq-payg", "subq"} {
		for _, id := range subqIDs {
			if pid == "subq" && !same(family(id), savant) {
				continue // the plugin serves Savant only
			}
			if pr, ok := EffectivePrice(pid, id); !ok || !same(pr, family(id)) {
				t.Errorf("EffectivePrice(%s, %s) = %+v, %v; want %+v", pid, id, pr, ok, family(id))
			}
		}
	}

	// the price the user typed stands over SubQ's
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{
		settings.AnyProvider + "subq-savant-1.5": settings.StatedPrice(catalog.Price{Input: 0.05, Output: 0.25, CacheRead: 0.005}),
		"subq-payg/subq-snap-1.3":                settings.StatedPrice(catalog.Price{Input: 0.02, CacheRead: 0.02}),
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		pid, id string
		want    catalog.Price
	}{
		{"subq-payg", "subq-savant-1.5", catalog.Price{Input: 0.05, Output: 0.25, CacheRead: 0.005}},
		{"subq", "subq-savant-1.5", catalog.Price{Input: 0.05, Output: 0.25, CacheRead: 0.005}},
		{"subq-payg", "subq-snap-1.3", catalog.Price{Input: 0.02, CacheRead: 0.02}},
		{"subq-payg", "subq-savant-1.4", savant},
	} {
		if pr, ok := EffectivePrice(c.pid, c.id); !ok || !same(pr, c.want) {
			t.Errorf("with the user's prices, EffectivePrice(%s, %s) = %+v, %v; want %+v", c.pid, c.id, pr, ok, c.want)
		}
	}
}
