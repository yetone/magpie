package library

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
)

// Which of a plugin's tools the Library holds another computer from at
// the plugin tools' own addresses: one turned off alone, all of a plugin
// hidden from agents or whose server the user removed; none before the
// plugin has a server. An unreadable Library says so.
func TestPluginToolsOffForAnotherComputer(t *testing.T) {
	sandbox(t)
	fakePluginTools(t, search1api)
	name := plugin.Name(search1api)
	want := func(when string, search, crawl bool) {
		t.Helper()
		off, err := gateway.PluginToolsOff()
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if s, c := off(name, "search"), off(name, "crawl"); s != search || c != crawl {
			t.Errorf("%s: search off %v, crawl off %v, want %v, %v", when, s, c, search, crawl)
		}
		if off("opencode-other", "search") {
			t.Errorf("%s: another plugin's tool is off", when)
		}
	}
	want("no Library yet", false, false)
	if _, err := adoptPluginTools(); err != nil {
		t.Fatal(err)
	}
	want("its server added", false, false)
	ok(t)(change(func(l *Library) error { l.server("search1api").DisabledTools = []string{"crawl"}; return nil }))
	want("crawl turned off", false, true)
	ok(t)(PluginServerOn(name, false))
	want("hidden from agents", true, true)
	ok(t)(PluginServerOn(name, true))
	want("shown again", false, true)

	whole, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(), whole[:len(whole)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := gateway.PluginToolsOff(); err == nil {
		t.Error("a library.json cut short reads as nothing turned off")
	}
	if err := os.WriteFile(path(), whole, 0o600); err != nil {
		t.Fatal(err)
	}
	ok(t)(RemoveServer("search1api"))
	want("its server removed", true, true)
}
