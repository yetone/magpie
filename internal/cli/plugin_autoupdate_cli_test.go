package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// magpie plugin autoupdate shows a plugin's automatic updates, and keeps
// the user's choice (@ApocalypseYun on X): off for a community plugin,
// on for anyone else's, default for magpie's again. A flag or a value it
// doesn't know is refused, never written.
func TestPluginAutoUpdateCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("NO_COLOR", "1")
	const ours, theirs = "@magpie-community/opencode-zed-auth", "opencode-gemini-auth"
	list := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
	if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, []byte(`{"plugins":[{"spec":"`+ours+`@latest"},{"spec":"`+theirs+`@latest"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	say := func(want string, args ...string) {
		t.Helper()
		out, err := stdoutOf(t, func() error { return pluginCmd(append([]string{"plugin", "autoupdate"}, args...)) })
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, want) {
			t.Fatalf("%v said %q, want %q", args, out, want)
		}
	}
	choice := func(name string) string {
		t.Helper()
		for _, e := range plugin.Load().Plugins {
			if plugin.Name(e.Spec) == name {
				return e.AutoUpdate
			}
		}
		t.Fatalf("no %s", name)
		return ""
	}
	say("automatic updates: on (magpie updates it by itself within the hour, magpie's default)", ours)
	say("automatic updates: off (you update it, magpie's default)", theirs)
	say("automatic updates: off (you update it)", ours, "off")
	say("automatic updates: on (magpie updates it by itself within the hour)", theirs, "on")
	if choice(ours) != "off" || choice(theirs) != "on" {
		t.Fatalf("kept %q, %q", choice(ours), choice(theirs))
	}
	say("magpie's default", ours, "default")
	if choice(ours) != "" {
		t.Fatalf("default kept %q", choice(ours))
	}
	// a plugin turned off says what its switch is, and that it waits
	// until it is on (jjiabdhhdhjiann on X: it said off whatever was set)
	for _, n := range []string{ours, theirs} {
		if err := plugin.SetOff(n, true); err != nil {
			t.Fatal(err)
		}
	}
	say("automatic updates: on (magpie updates it by itself within the hour once it is turned on; it is off now)", theirs)
	say("automatic updates: on (magpie updates it by itself within the hour once it is turned on; it is off now, magpie's default)", ours)
	if err := plugin.SetOff(theirs, false); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"--help", "sometimes"} {
		if _, err := stdoutOf(t, func() error { return pluginCmd([]string{"plugin", "autoupdate", theirs, bad}) }); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	if choice(theirs) != "on" {
		t.Fatalf("a refused value changed the choice: %q", choice(theirs))
	}
}
