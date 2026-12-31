package gui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// A plugin that gives web search APIs has their names in what the
// Installed list is drawn from, so its row isn't a provider's that signs in
// to nothing. One with none has no such field, nor has one switched off,
// which gives none until it is on.
func TestPluginStateNamesItsSearches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	t.Setenv("PATH", t.TempDir())
	specs := map[string]string{}
	var l plugin.List
	noted := map[string][]map[string]string{}
	for _, n := range []string{"mix", "off", "plain"} {
		dir := filepath.Join(home, n)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+n+`","version":"1.0.0","main":"index.js"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		specs[n] = dir
		l.Plugins = append(l.Plugins, plugin.Entry{Spec: dir, Off: n == "off"})
		if n != "plain" {
			noted[dir] = []map[string]string{{"id": "a", "name": "Mojeek"}, {"id": "b", "name": "Search Mix"}}
		}
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"plugins.json": l, "plugin-searches.json": noted} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string][]string{}
	for _, j := range pluginsState(context.Background(), nil).Plugins {
		got[j.Spec] = j.Searches
	}
	if len(got) != 3 {
		t.Fatalf("the plugins: %v", got)
	}
	if want := []string{"Mojeek", "Search Mix"}; !slices.Equal(got[specs["mix"]], want) {
		t.Errorf("searches: %q, want %q", got[specs["mix"]], want)
	}
	for _, n := range []string{"off", "plain"} {
		if got[specs[n]] != nil {
			t.Errorf("%s: searches %q, want none", n, got[specs[n]])
		}
	}
}
