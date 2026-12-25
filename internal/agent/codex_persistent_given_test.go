package agent

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// MiPoNianYou on X: a custom provider's Astra had no Persistent in Codex.
// Given it by hand (Model settings, --reasoning-override), Codex's list
// offers it on that model, under the relay's own name for it too, and on
// no other; other agents, which can't say it, aren't offered it.
func TestCodexCatalogPersistentGivenByHand(t *testing.T) {
	home := syncHome(t)
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"house-day", "house-other"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("relay", p.Base(provider.Responses), []catalog.Model{{ID: "house-day", Efforts: levels}, {ID: "house-other", Efforts: levels}}); err != nil {
		t.Fatal(err)
	}
	given := append(slices.Clone(levels), "persistent")
	if err := provider.SetModelPrefs("relay", map[string]provider.ModelPref{"house-day": {Override: &given}}); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Fields[0].Set("relay/house-day"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Models []struct {
			Slug   string `json:"slug"`
			Levels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	raw := readFile(filepath.Join(home, ".codex", "magpie-models.json"))
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	seen := 0
	for _, m := range got.Models {
		want, ok := map[string]bool{"relay/house-day": true, "relay/house-other": false}[m.Slug]
		if !ok {
			continue
		}
		seen++
		var ls []string
		for _, l := range m.Levels {
			ls = append(ls, l.Effort)
		}
		if slices.Contains(ls, "persistent") != want {
			t.Errorf("Codex is offered %v on %s", ls, m.Slug)
		}
	}
	if seen != 2 {
		t.Errorf("%d of the two models are in Codex's list: %s", seen, raw)
	}
}
