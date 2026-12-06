package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Zaneyunlive on X couldn't find agy's models in a routing group's picker:
// with Only switch agy's sign-in ticked its provider serves nothing through
// magpie, while its Providers row said "signed in · 2 models". The row is
// told the agent it is kept to (keptTo), and only then.
func TestProviderRowSaysKeptToAgent(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_BUN", "") // nothing here runs a plugin
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: "agy-spec"}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{ID: "agy-cli", Name: "Antigravity CLI", Spec: "agy-spec"}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	old := markAgyOn
	markAgyOn = func([]provider.Login) provider.AgySignIn { return provider.AgySignIn{} }
	t.Cleanup(func() { markAgyOn = old })

	agy := provider.PluginForTest("agy-cli", "agy-cli")
	if out := providerInfo(agy, nil); out.KeptTo != "" {
		t.Fatalf("not switch-only, keptTo %q", out.KeptTo)
	}
	agy.SwitchOnly = true
	out := providerInfo(agy, nil)
	if out.KeptTo != "agy" {
		t.Fatalf("switch-only agy-cli, keptTo %q, want agy", out.KeptTo)
	}
	if b, _ := json.Marshal(out); !strings.Contains(string(b), `"keptTo":"agy"`) {
		t.Fatalf("on the wire: %s", b)
	}
	// another plugin's switch-only keeps nothing to an agent
	other := provider.PluginForTest("cursor", "cursor")
	other.SwitchOnly = true
	if out := providerInfo(other, nil); out.KeptTo != "" {
		t.Fatalf("cursor switch-only, keptTo %q", out.KeptTo)
	}
}
