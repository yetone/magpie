package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's config.provider[id].website reaches its provider card, and only
// an absolute https URL does: a javascript:, file: or plain http one, which
// the card's link would hand to /api/open, is dropped (#9057).
func TestPluginProviderWebsite(t *testing.T) {
	bun := testenv.Bun(t)
	fixture, err := filepath.Abs("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ given, want string }{
		{"https://fake.invalid/docs?lang=en#start", "https://fake.invalid/docs?lang=en#start"},
		{"  https://fake.invalid  ", "https://fake.invalid/"},
		{"javascript:alert(1)", ""},
		{"file:///etc/passwd", ""},
		{"http://fake.invalid/", ""},
		{"//fake.invalid/", ""},
		{"fake.invalid", ""},
	} {
		t.Run(c.given, func(t *testing.T) {
			testenv.SetHome(t, t.TempDir())
			t.Setenv("MAGPIE_BUN", bun)
			t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
			t.Setenv("FAKE_WEBSITE", c.given)
			t.Cleanup(plugin.Settle)
			if _, err := plugin.Add(t.Context(), fixture); err != nil {
				t.Fatal(err)
			}
			id, err := provider.PluginAPIKey(t.Context(), "fakeco", 0, nil, "test-key")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := plugin.Providers(t.Context()); err != nil {
				t.Fatal(err)
			}

			mux := http.NewServeMux()
			providerRoutes(mux, nil)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/providers", nil))
			if w.Code != http.StatusOK {
				t.Fatalf("GET /api/providers: %d %s", w.Code, w.Body)
			}
			var state providersJSON
			if err := json.NewDecoder(w.Body).Decode(&state); err != nil {
				t.Fatal(err)
			}
			for _, p := range state.Providers {
				if p.ID == id {
					if p.Website != c.want {
						t.Errorf("website %q gave the card %q, want %q", c.given, p.Website, c.want)
					}
					return
				}
			}
			t.Fatalf("GET /api/providers did not list %s", id)
		})
	}
}
