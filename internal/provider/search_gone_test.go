package provider

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// A plugin's search API whose plugin no plugin on gives now (Guanran928 on
// X: the withdrawn Antigravity plugin's) was named by its whole id,
// "antigravity:antigravity", the one name twice. It is named for its
// plugin, says its plugin is gone, and a plugins list that can't be read
// says not gone: unknown, never gone.
func TestSearchAPIWhosePluginIsGone(t *testing.T) {
	claudeHome(t)
	gone := SearchAPI{Vendor: "antigravity:antigravity"}
	if n := gone.Name(); n != "antigravity" {
		t.Fatalf("name %q, want the plugin's, antigravity", n)
	}
	if s := plugin.SearchShort("@magpie-community/opencode-antigravity-auth@0.3.1"); s+":antigravity" != gone.Vendor {
		t.Fatalf("the plugin's part %q", s)
	}
	if n := (SearchAPI{Vendor: "tavily"}).Name(); n != "Tavily" {
		t.Fatalf("a built-in vendor's name %q", n)
	}
	if n := (SearchAPI{Vendor: "nothing-known"}).Name(); n != "nothing-known" {
		t.Fatalf("an id with no plugin part %q", n)
	}

	write := func(body string) {
		t.Helper()
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plugin.ListPath(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// no plugins: gone; a built-in vendor never is
	write(`{"plugins":[]}`)
	if !SearchPluginGone(gone.Vendor) {
		t.Fatal("no plugin on gives it, so it is gone")
	}
	if SearchPluginGone("tavily") {
		t.Fatal("a built-in vendor is never gone")
	}
	// its plugin on: not gone; another plugin on, or its own off: gone
	write(`{"plugins":[{"spec":"@magpie-community/opencode-antigravity-auth@0.3.1"}]}`)
	if SearchPluginGone(gone.Vendor) {
		t.Fatal("its plugin is on")
	}
	write(`{"plugins":[{"spec":"@magpie-community/opencode-antigravity-auth","off":true},{"spec":"@magpie-community/opencode-agy-cli-auth"}]}`)
	if !SearchPluginGone(gone.Vendor) {
		t.Fatal("its plugin is off and another is on, so it is gone")
	}
	if SearchPluginGone("agy-cli:antigravity") {
		t.Fatal("agy-cli is on")
	}
	// a list that can't be read: unknown, never gone
	write(`{"plugins":[`)
	if SearchPluginGone(gone.Vendor) {
		t.Fatal("an unreadable plugins list said gone")
	}
}
