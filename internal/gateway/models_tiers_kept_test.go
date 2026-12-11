package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The tiers /v1/models names on each model are worked out once while the
// catalog stays the same, not on every call: each call built Codex's whole
// catalog again for them. A change to the providers is listed with its
// tiers on the next call.
func TestModelsListTiersKeptWhileCatalogIs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	relay := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-6.1-sol", "glm-5"}, Responses: "http://relay.invalid/v1"}
	if err := provider.Save(relay); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	tiers := func() map[string]string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/models", nil))
		var list struct {
			Data []struct {
				ID    string `json:"id"`
				Tiers []struct {
					ID string `json:"id"`
				} `json:"service_tiers"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		got := map[string]string{}
		for _, m := range list.Data {
			s := ""
			for _, x := range m.Tiers {
				s += x.ID + " "
			}
			got[m.ID] = s
		}
		return got
	}
	was := codexTiersBuilt.Load()
	for i := range 3 {
		got := tiers()
		if s := got["relay/gpt-6.1-sol"]; s != "priority ultrafast " {
			t.Fatalf("call %d: relay/gpt-6.1-sol tiers %q, want \"priority ultrafast \"", i, s)
		}
		if s, ok := got["relay/glm-5"]; !ok || s != "" {
			t.Fatalf("call %d: relay/glm-5 tiers %q (listed %v), want none", i, s, ok)
		}
	}
	if n := codexTiersBuilt.Load() - was; n != 1 {
		t.Errorf("three calls with the catalog unchanged worked the tiers out %d times, want once", n)
	}

	relay.Models = append(relay.Models, "gpt-6.1")
	if err := provider.Save(relay); err != nil {
		t.Fatal(err)
	}
	if s, ok := tiers()["relay/gpt-6.1"]; !ok || s == "" {
		t.Errorf("a model added since: tiers %q (listed %v), want its own", s, ok)
	}
}
