package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// swag15183972801 on X asked where agy-tui's quota is. An agy-tui that
// reads usage (0.1.14 and later), and agy-cli (#8908), have their rows
// refreshed one by one, as another plugin's are: no noUsage, and no
// askedUsage, which once gave agy-cli's refresh to the row of the account
// agy is on alone. An older agy-tui, with no usage hook, and the withdrawn
// Antigravity plugin still say magpie doesn't read theirs.
func TestAgyTUIRowsRefreshOneByOne(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_BUN", "") // nothing here runs a plugin
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	old := markAgyOn
	markAgyOn = func([]provider.Login) provider.AgySignIn { return provider.AgySignIn{} }
	t.Cleanup(func() { markAgyOn = old })
	t.Cleanup(func() { plugin.UseCached(nil) })
	row := func(id string, usage bool) map[string]any {
		t.Helper()
		b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: id + "-spec"}}})
		if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		plugin.UseCached([]plugin.Provider{{ID: id, Name: id, Spec: id + "-spec", Usage: usage}})
		out := providerInfo(provider.PluginForTest(id, id), nil)
		b, err := json.Marshal(out.Account)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]any{}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, c := range []struct {
		id             string
		usage          bool
		noUsage, asked bool
	}{
		{"agy-tui", true, false, false},
		{"agy-tui", false, true, false},
		{"antigravity", true, true, false},
		{"agy-cli", true, false, false},
	} {
		got := row(c.id, c.usage)
		if got["noUsage"] == true != c.noUsage || got["askedUsage"] == true != c.asked {
			t.Errorf("%s (usage hook %v): noUsage %v, askedUsage %v, want %v, %v", c.id, c.usage, got["noUsage"], got["askedUsage"], c.noUsage, c.asked)
		}
	}
}
