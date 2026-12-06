package agent

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The catalog Codex actually reads is rebuilt by model picks and Sync, so
// adding the legacy Fast field by hand was lost again (#7104, p1ac4).
func TestCodexGroupLegacyFastTiersReachDisk(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "sub", Name: "HTTP GPT", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-6-sol"}}); err != nil {
		t.Fatal(err)
	}
	for _, g := range []provider.Group{
		{ID: "gpt-adaptive", Name: "Adaptive GPT", Members: []string{"sub/gpt-6-sol"}},
		{ID: "standard", Name: "Standard", Members: []string{"relay/glm-4.6"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	cx := codex(home)
	if err := cx.Field("model").Set("group/gpt-adaptive"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "magpie-models.json")
	check := func(logFixture bool) {
		t.Helper()
		var list struct {
			Models []map[string]any `json:"models"`
		}
		if err := json.Unmarshal([]byte(readFile(path)), &list); err != nil {
			t.Fatal(err)
		}
		found := 0
		fixture := map[string]any{}
		for _, m := range list.Models {
			id, _ := m["slug"].(string)
			if id != "group/gpt-adaptive" && id != "group/standard" {
				continue
			}
			found++
			fixture[id] = map[string]any{"additional_speed_tiers": m["additional_speed_tiers"], "service_tiers": m["service_tiers"]}
			if id == "group/gpt-adaptive" {
				if !reflect.DeepEqual(m["additional_speed_tiers"], []any{"fast"}) {
					t.Errorf("priority group on disk has no legacy Fast toggle: %v", m["additional_speed_tiers"])
				}
				ts, _ := m["service_tiers"].([]any)
				if len(ts) == 0 || ts[0].(map[string]any)["id"] != "priority" {
					t.Errorf("priority group lost service_tiers: %v", ts)
				}
			} else if m["additional_speed_tiers"] != nil {
				t.Errorf("standard group offers Fast: %v", m["additional_speed_tiers"])
			}
		}
		if found != 2 {
			t.Fatalf("written catalog has %d of 2 groups", found)
		}
		if logFixture {
			b, err := json.Marshal(fixture)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("legacy_fast_consumer_fixture=%s", b)
		}
	}
	check(false)
	// A normal refresh regenerates the list after a stale manual fix.
	writeFile(t, path, `{"models":[{"slug":"group/gpt-adaptive","additional_speed_tiers":["wrong"]},{"slug":"group/standard","additional_speed_tiers":["fast"]}]}`)
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	check(true)
}
