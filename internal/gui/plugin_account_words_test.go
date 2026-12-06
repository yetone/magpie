package gui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// The editor calls a plugin provider's accounts Keys only when every saved
// account is an API key (#7819); an API method on offer says nothing about
// the OAuth accounts already saved, and no accounts keep Accounts.
func TestPluginSubscriptionsNameOnlyActualKeys(t *testing.T) {
	t.Cleanup(func() { plugin.UseCached(nil) })
	for _, c := range []struct {
		name  string
		types []string
		keys  bool
	}{
		{"keys", []string{"api", "api"}, true},
		{"oauth", []string{"oauth", "oauth"}, false},
		{"mixed", []string{"api", "oauth"}, false},
		{"unknown", []string{"api", ""}, false},
		{"empty", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := pluginsSandbox(t)
			if err := os.MkdirAll(cfg, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg, "plugins.json"), []byte(`{"plugins":[{"spec":"account-words-fixture"}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			pp := plugin.Provider{ID: "account-words-fixture", Spec: "account-words-fixture", Methods: []plugin.Method{{Type: "api"}}}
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
