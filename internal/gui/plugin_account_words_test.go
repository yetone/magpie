package gui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// The editor calls a plugin provider's accounts Keys only when the plugin
// offers a real API-key method and every saved account is an API key
// (#7819). An API method on offer says nothing about OAuth accounts already
// saved, OAuth-only or keyless-only plugins whose callbacks saved OpenCode
// "api" records keep Accounts, and no accounts keep Accounts.
func TestPluginSubscriptionsNameOnlyActualKeys(t *testing.T) {
	t.Cleanup(func() { plugin.UseCached(nil) })
	apiMethod := []plugin.Method{{Type: "api"}}
	for _, c := range []struct {
		name    string
		methods []plugin.Method
		types   []string
		keys    bool
	}{
		{"keys", apiMethod, []string{"api", "api"}, true},
		{"keyAsked", []plugin.Method{{Type: "api", KeyAsked: true}}, []string{"api"}, true},
		{"keylessKeyAsked", []plugin.Method{{Type: "api", Keyless: true, KeyAsked: true}}, []string{"api"}, true},
		{"mixedMethodsAllAPI", []plugin.Method{{Type: "oauth"}, {Type: "api"}}, []string{"api", "api"}, true},
		{"oauthOnlyWithAPIAuth", []plugin.Method{{Type: "oauth", Label: "Sign in with Google"}}, []string{"api", "api"}, false},
		{"keylessOnly", []plugin.Method{{Type: "api", Keyless: true}}, []string{"api"}, false},
		{"noMethods", nil, []string{"api"}, false},
		{"oauth", apiMethod, []string{"oauth", "oauth"}, false},
		{"mixed", apiMethod, []string{"api", "oauth"}, false},
		{"unknown", apiMethod, []string{"api", ""}, false},
		{"empty", apiMethod, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := pluginsSandbox(t)
			if err := os.MkdirAll(cfg, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg, "plugins.json"), []byte(`{"plugins":[{"spec":"account-words-fixture"}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			pp := plugin.Provider{ID: "account-words-fixture", Spec: "account-words-fixture", Methods: c.methods}
			auth := map[string]map[string]string{}
			for i, typ := range c.types {
				auth[fmt.Sprintf("%s#%d", pp.ID, i)] = map[string]string{"type": typ, "key": "fixture-api-credential"}
			}
			b, err := json.Marshal(auth)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
				t.Fatal(err)
			}
			plugin.UseCached([]plugin.Provider{pp})
			b, err = json.Marshal(pluginSubs())
			if err != nil {
				t.Fatal(err)
			}
			var out []struct {
				Keys bool `json:"keys"`
			}
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatal(err)
			}
			if len(out) != 1 || out[0].Keys != c.keys {
				t.Fatalf("editor metadata for %s = %s, want keys=%v", c.name, b, c.keys)
			}
		})
	}
}
