package codexcat

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// p1ac4's Lody adapter (#7104) reads Codex's legacy speed names instead of
// service_tiers. Generated priority entries need both representations;
// Keep must not carry an old Fast advertisement onto a now-slower group.
func TestCodexCatalogLegacyFastTiers(t *testing.T) {
	v1Home(t, `{"models":[]}`)
	ms := []catalog.Model{
		{ID: "group/gpt-adaptive", Name: "Adaptive GPT", Fast: true},
		{ID: "group/priority", Name: "Priority", Tiers: []string{"priority", "ultrafast"}},
		{ID: "group/standard", Name: "Standard"},
		{ID: "group/flex", Name: "Flex", Tiers: []string{"flex"}},
		{ID: "group/ultrafast", Name: "Ultrafast only", Tiers: []string{"ultrafast"}},
		{ID: "relay/gpt-6-sol", Name: "HTTP GPT", OwnTier: true},
	}
	check := func(b []byte) {
		t.Helper()
		var list struct {
			Models []struct {
				Slug   string   `json:"slug"`
				Speeds []string `json:"additional_speed_tiers"`
				Tiers  []struct {
					ID string `json:"id"`
				} `json:"service_tiers"`
				Note string `json:"x_note"`
			} `json:"models"`
		}
		if err := json.Unmarshal(b, &list); err != nil || len(list.Models) != len(ms) {
			t.Fatalf("catalog: %v, models %d", err, len(list.Models))
		}
		for i, m := range list.Models {
			wantFast := i == 0 || i == 1 || i == 5
			var want []string
			if wantFast {
				want = []string{"fast"}
				if len(m.Tiers) == 0 || m.Tiers[0].ID != "priority" {
					t.Errorf("%s lost priority: %v", m.Slug, m.Tiers)
				}
			}
			if !reflect.DeepEqual(m.Speeds, want) {
				t.Errorf("%s speed tiers %v, want %v", m.Slug, m.Speeds, want)
			}
			if i == 1 && (len(m.Tiers) != 2 || m.Tiers[1].ID != "ultrafast") {
				t.Errorf("%s lost its independent Ultrafast service tier: %v", m.Slug, m.Tiers)
			}
		}
	}
	b := Catalog(ms)
	check(b)
	cur := []byte(`{"models":[
		{"slug":"group/gpt-adaptive","additional_speed_tiers":["wrong"],"x_note":"mine"},
		{"slug":"group/standard","additional_speed_tiers":["fast"],"x_note":"mine"}
	]}`)
	kept := Keep(cur, b)
	check(kept)
	var notes struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(kept, &notes); err != nil {
		t.Fatal(err)
	}
	if notes.Models[0]["x_note"] != "mine" || notes.Models[2]["x_note"] != "mine" {
		t.Error("refresh discarded unrelated user keys")
	}
}
