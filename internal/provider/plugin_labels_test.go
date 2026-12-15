package provider

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// OAuth-only and keyless-only plugins (such as agy-tui, agy-cli, and
// opencode-zen-free) may store an OpenCode "api" record holding an opaque
// handle or shared token. Their unnamed accounts must not be labelled
// "API key …xxxx" or "API key", while real API-key plugins and fixtures
// without declared methods keep their API key labels.
func TestPluginLabelsSkipAPIKeyWordsForNonKeyPlugins(t *testing.T) {
	cases := []struct {
		name  string
		pp    plugin.Provider
		named map[string]string
		want  map[string]string
	}{
		{
			name: "oauthOnlyHandleAccounts",
			pp: plugin.Provider{
				ID:      "oauth-cli",
				Methods: []plugin.Method{{Type: "oauth", Label: "Sign in with Google"}},
				Accounts: []plugin.Account{
					{Key: "oauth-cli", Type: "api", Hint: "1ba8"},
					{Key: "oauth-cli#z0ol2e", Type: "api", Hint: "8f17"},
				},
			},
			want: map[string]string{
				"oauth-cli":        "Signed in",
				"oauth-cli#z0ol2e": "Signed in (z0ol2e)",
			},
		},
		{
			name: "oauthOnlyEmailAndFallback",
			pp: plugin.Provider{
				ID:      "oauth-cli",
				Methods: []plugin.Method{{Type: "oauth", Label: "Sign in with Google"}},
				Accounts: []plugin.Account{
					{Key: "oauth-cli", Type: "api", AccountID: "alice@example.com", Hint: "1ba8"},
					{Key: "oauth-cli#z0ol2e", Type: "api", Hint: "8f17"},
				},
			},
			want: map[string]string{
				"oauth-cli":        "alice@example.com",
				"oauth-cli#z0ol2e": "Signed in",
			},
		},
		{
			name: "keylessOnlyPublic",
			pp: plugin.Provider{
				ID:       "zen-free",
				Methods:  []plugin.Method{{Type: "api", Label: "Free access", Keyless: true}},
				Accounts: []plugin.Account{{Key: "zen-free", Type: "api"}},
			},
			want: map[string]string{
				"zen-free": "Signed in",
			},
		},
		{
			name: "realAPIKeyPlugin",
			pp: plugin.Provider{
				ID:      "keyco",
				Methods: []plugin.Method{{Type: "api", Label: "API key"}},
				Accounts: []plugin.Account{
					{Key: "keyco", Type: "api", Hint: "abcd"},
					{Key: "keyco#second", Type: "api"},
				},
			},
			want: map[string]string{
				"keyco":        "API key …abcd",
				"keyco#second": "API key",
			},
		},
		{
			name: "keylessWithKeyAskedStillAPIKey",
			pp: plugin.Provider{
				ID:       "promptkey",
				Methods:  []plugin.Method{{Type: "api", Keyless: true, KeyAsked: true}},
				Accounts: []plugin.Account{{Key: "promptkey", Type: "api", Hint: "9999"}},
			},
			want: map[string]string{
				"promptkey": "API key …9999",
			},
		},
		{
			name: "unknownMethodsFallbackKeepsAPIKey",
			pp: plugin.Provider{
				ID:       "legacy-cache",
				Accounts: []plugin.Account{{Key: "legacy-cache", Type: "api", Hint: "57c6"}},
			},
			want: map[string]string{
				"legacy-cache": "API key …57c6",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := pluginLabels(c.pp, c.named)
			if !maps.Equal(got, c.want) {
				t.Fatalf("pluginLabels = %#v, want %#v", got, c.want)
			}
		})
	}
}

// Upgrading an OAuth-only plugin whose logins.json previously stored
// "API key …xxxx" labels renames those entries in place while preserving
// account order and enabled state.
func TestPluginLoginsRenamesOldAPIKeyLabelsForOAuthOnlyPlugin(t *testing.T) {
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	t.Cleanup(func() { plugin.UseCached(nil) })
	t.Cleanup(ForgetAccounts)

	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[{"spec":"oauth-handle-fixture"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.AuthPath(), []byte(`{
		"oauth-handle": {"type": "api", "key": "oauth-handle:1ccd63054ae31ba8"},
		"oauth-handle#z0ol2e": {"type": "api", "key": "oauth-handle:71b48e5e6fa78f17"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeLogins([]savedLogin{
		{Agent: "plugin:oauth-handle", User: "API key …8f17", Home: "oauth-handle#z0ol2e", On: true, First: true},
		{Agent: "plugin:oauth-handle", User: "API key …1ba8", Home: "oauth-handle", On: false},
	}); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{
		ID:      "oauth-handle",
		Name:    "OAuth Handle",
		Spec:    "oauth-handle-fixture",
		Methods: []plugin.Method{{Type: "oauth", Label: "Sign in with Google"}},
		Models:  []plugin.Model{{ID: "m1", NPM: "@ai-sdk/openai-compatible"}},
	}})

	ls := pluginLogins(plugin.Cached()[0])
	if len(ls) != 2 {
		t.Fatalf("pluginLogins len = %d, want 2: %+v", len(ls), ls)
	}
	if ls[0].User != "Signed in (z0ol2e)" || !ls[0].Active || !ls[0].On {
		t.Errorf("first login = %+v, want active/on Signed in (z0ol2e)", ls[0])
	}
	if ls[1].User != "Signed in" || ls[1].Active || ls[1].On {
		t.Errorf("second login = %+v, want inactive/off Signed in", ls[1])
	}
}
