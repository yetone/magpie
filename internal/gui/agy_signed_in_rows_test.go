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

// #1762: agy-cli's rows marked magpie's own pick active, which is only
// what magpie last did, while agy may have been signed in to another
// account outside magpie. /api/providers marks the account agy's keyring
// names (provider.MarkAgyOn) and says, beside the rows, which one that
// is, magpie's pick when it differs, and why it couldn't be read, under
// the names app.js reads. Another plugin's rows aren't read for it.
func TestAgyCLIRowsMarkAgysSignIn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_BUN", "") // nothing here runs a plugin
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: "agy-spec"}, {Spec: "other-spec"}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{ID: "agy-cli", Name: "Antigravity CLI", Spec: "agy-spec"}, {ID: "other", Name: "Other", Spec: "other-spec"}})
	t.Cleanup(func() { plugin.UseCached(nil) })
	var asked []string
	old := markAgyOn
	markAgyOn = func(ls []provider.Login) provider.AgySignIn {
		asked = append(asked, "agy-cli")
		return provider.AgySignIn{On: "c@x.com", Picked: "a@x.com"}
	}
	t.Cleanup(func() { markAgyOn = old })

	out := providerInfo(provider.PluginForTest("agy-cli", "agy-cli"), nil)
	b, err := json.Marshal(out.Account)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["agyOn"] != "c@x.com" || got["agyPicked"] != "a@x.com" {
		t.Fatalf("agy-cli's account says agyOn %v, agyPicked %v: %s", got["agyOn"], got["agyPicked"], b)
	}
	if len(asked) != 1 {
		t.Fatalf("agy's keyring read %d times for one provider", len(asked))
	}

	asked = nil
	o := providerInfo(provider.PluginForTest("other", "other"), nil)
	b, _ = json.Marshal(o.Account)
	if len(asked) != 0 || json.Unmarshal(b, &got) != nil {
		t.Fatalf("another plugin read agy's keyring: %v", asked)
	}
	got = map[string]any{}
	_ = json.Unmarshal(b, &got)
	if _, ok := got["agyOn"]; ok {
		t.Fatalf("another plugin's account says agyOn: %s", b)
	}
}
