package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Axel Burks on Discord: a plugin may give a model a few words of its own
// (m.tag) to tell it apart, which an agent's model picker and its Agents
// row draw beside the load badge. A model the plugin gives none has none.
func TestPluginModelTagReachesThePicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	spec := "@magpie-community/opencode-tagco-auth"
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": spec}}})
	write("plugin-auth.json", map[string]map[string]any{"tagco": {"type": "api", "key": "k"}})
	plugin.UseCached([]plugin.Provider{{ID: "tagco", Spec: spec, Name: "TagCo",
		Models:   []plugin.Model{{ID: "wide", Name: "Wide", Tag: "1M context"}, {ID: "plain", Name: "Plain"}},
		Accounts: []plugin.Account{{Key: "tagco", Type: "api"}}}})
	t.Cleanup(plugin.Settle)
	got := map[string]Option{}
	for _, o := range viaMagpie("opencode", "magpie/") {
		got[o.Ref] = o
	}
	if o, ok := got["tagco/wide"]; !ok || o.Tag != "1M context" {
		t.Fatalf("the tagged model: %+v %v", o, ok)
	}
	if o, ok := got["tagco/plain"]; !ok || o.Tag != "" {
		t.Fatalf("the model with no tag: %+v %v", o, ok)
	}
}
