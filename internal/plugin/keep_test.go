package plugin

import (
	"path/filepath"
	"testing"
)

// A plugin the user keeps though it goes unused (Freedom on Discord,
// #11126) stays kept in plugins.json: Keep marks only the plugins named,
// by spec or by name; a name no plugin has writes nothing; and a kept
// plugin removed and installed again is kept still, as its other choices
// are.
func TestKeepMarksOnlyThePluginsNamed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	if err := save(List{Plugins: []Entry{
		{Spec: "magpie-plugin-msmoli@latest"},
		{Spec: "@magpie-community/opencode-zed-auth@latest"},
		{Spec: "opencode-other-auth@latest"},
	}}); err != nil {
		t.Fatal(err)
	}
	kept := func() map[string]bool {
		l, err := LoadNow()
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, e := range l.Plugins {
			m[e.Spec] = e.Kept
		}
		return m
	}
	if err := Keep([]string{"magpie-plugin-msmoli@latest", "opencode-other-auth"}); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"magpie-plugin-msmoli@latest": true, "@magpie-community/opencode-zed-auth@latest": false, "opencode-other-auth@latest": true}
	if got := kept(); len(got) != 3 || got["magpie-plugin-msmoli@latest"] != true || got["@magpie-community/opencode-zed-auth@latest"] || got["opencode-other-auth@latest"] != true {
		t.Fatalf("kept = %v, want %v", got, want)
	}
	if err := Keep(nil); err == nil {
		t.Fatal("a Keep of nothing passed")
	}
	if err := Keep([]string{"@magpie-community/opencode-zed-auth@latest", "no-such-plugin"}); err == nil {
		t.Fatal("a plugin not installed was kept")
	}
	if kept()["@magpie-community/opencode-zed-auth@latest"] {
		t.Fatal("a Keep that failed wrote the plugin before it")
	}

	// removed and installed again: kept still
	l, err := LoadNow()
	if err != nil {
		t.Fatal(err)
	}
	setLeft(&l, l.Plugins[0], 0)
	var e Entry
	takeLeft(&l, &e, "magpie-plugin-msmoli@latest", PackageName("magpie-plugin-msmoli@latest"))
	if !e.Kept {
		t.Fatal("a kept plugin installed again is no longer kept")
	}
}
