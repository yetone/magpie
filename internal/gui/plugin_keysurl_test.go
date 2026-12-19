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

// A plugin's auth.keysUrl, the page its API keys are made on, reaches the
// Add sheet's plugin (pluginSubs, sub.plugin.keysUrl beside the key's
// field) and its provider's row (/api/providers), and only an absolute
// http(s) one without a user name does: a javascript: or file: one, or
// https://vendor@elsewhere, which reads as the vendor's page and is
// elsewhere's, is dropped. The page opens it only after the user has seen
// its host (openKeysPage, plugin-keys-url.test.cjs).
func TestPluginKeysURL(t *testing.T) {
	bun := testenv.Bun(t)
	fixture, err := filepath.Abs("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ given, want string }{
		{"https://fake.invalid/keys?from=magpie", "https://fake.invalid/keys?from=magpie"},
		{"  http://fake.invalid  ", "http://fake.invalid/"},
		{"https://console.fake.invalid@evil.invalid/keys", ""},
		{"https://user:pass@fake.invalid/keys", ""},
		{"javascript:alert(1)", ""},
		{"file:///etc/passwd", ""},
		{"//fake.invalid/keys", ""},
		{"fake.invalid/keys", ""},
	} {
		t.Run(c.given, func(t *testing.T) {
			testenv.SetHome(t, t.TempDir())
			t.Setenv("MAGPIE_BUN", bun)
			t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
			t.Setenv("FAKE_KEYSURL", c.given)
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

			found := false
			for _, s := range pluginSubs() {
				if s.PID == "fakeco" {
					found = true
					if s.KeysURL != c.want {
						t.Errorf("keysUrl %q gave the Add sheet %q, want %q", c.given, s.KeysURL, c.want)
					}
				}
			}
			if !found {
				t.Fatal("pluginSubs did not list fakeco")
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
					if p.KeysURL != c.want {
						t.Errorf("keysUrl %q gave the provider's row %q, want %q", c.given, p.KeysURL, c.want)
					}
					return
				}
			}
			t.Fatalf("GET /api/providers did not list %s", id)
		})
	}
}
