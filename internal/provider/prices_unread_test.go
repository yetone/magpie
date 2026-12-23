package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// What a price is read from, there and broken, is unread; what was never
// there, or is away with its last list kept, is not.
func TestPricesUnread(t *testing.T) {
	claudeHome(t)
	Changed()
	defer plugin.ListInBackground(plugin.ListInBackground(false)) // no host is started here
	plugin.UseCached(nil)
	t.Cleanup(func() { plugin.UseCached(nil) })
	put := func(p, b string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		Changed()
	}
	want := func(what string, unread bool) {
		t.Helper()
		if got := PricesUnread(); got != unread {
			t.Errorf("%s: unread %v", what, got)
		}
	}
	in := func(name string) string { return filepath.Join(settings.Dir(), name) }

	want("nothing set", false)

	put(in("plugins.json"), `{"plugins":[{"spec":"@magpie-community/opencode-opendesign-auth","off":true}]}`)
	want("a plugin that is off, never listed", false)
	put(in("plugins.json"), `{"plugins":[{"spec":"@magpie-community/opencode-opendesign-auth"}]}`)
	want("a plugin never listed", true)
	put(in("plugin-providers.json"), `[{"id":"open`)
	want("its list broken", true)
	put(in("plugin-providers.json"), `[{"id":"opendesign","spec":"@magpie-community/opencode-opendesign-auth","name":"Open Design"}]`)
	want("its host not up, its last list kept", false)
	put(in("plugins.json"), `{"plugins":[{"sp`)
	want("plugins.json broken", true)
	os.Remove(in("plugins.json"))
	Changed()

	// port 1: nothing answers there
	if err := Save(Provider{ID: "office", Name: "Office", Preset: RemoteMagpiePreset, Chat: "http://127.0.0.1:1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	want("another computer's magpie, never listed", false)
	if err := catalog.SaveLive("office", "http://127.0.0.1:1", []catalog.Model{{ID: "codex/gpt-6.2-sol"}}); err != nil {
		t.Fatal(err)
	}
	want("it is away, its last list kept", false)
	put(catalog.LivePath("office"), `{"models":[{"i`)
	want("its last list broken", true)
	os.Remove(catalog.LivePath("office"))
	want("its last list gone", false)

	put(Path(), `{"providers":[{"id":"off`)
	want("providers.json broken", true)
	os.Remove(Path())
	Changed()
	want("no providers", false)
	put(settings.Path(), `{"modelPri`)
	want("settings.json broken", true)
}
