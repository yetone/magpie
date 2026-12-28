package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin whose installed version has a hole is updated without waiting
// for the plugins to be quiet, one kept from automatic updates included, up
// to the version without it. One turned off, one pinned and a folder of the
// user's own stay as they are, and a failed update is tried again.
func TestRaiseUnsafe(t *testing.T) {
	claudeHome(t)
	t.Cleanup(plugin.InUseForTest(true))
	pkg := filepath.Join(plugin.Dir(), "node_modules", filepath.FromSlash(AgyTUIPackage))
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := func(v string) {
		put(filepath.Join(pkg, "package.json"), `{"name":"`+AgyTUIPackage+`","version":"`+v+`"}`)
	}
	oldUp, oldRaise := upgradePlugin, raisePlugin
	t.Cleanup(func() { upgradePlugin, raisePlugin = oldUp, oldRaise })
	var did []string
	var fails error
	upgradePlugin = func(_ context.Context, name string) error {
		did = append(did, "upgrade "+name)
		if fails == nil {
			at("0.1.120")
		}
		return fails
	}
	raisePlugin = func(_ context.Context, name, v string) error {
		did = append(did, "raise "+name+" "+v)
		at(v)
		return nil
	}
	own := filepath.Join(t.TempDir(), "mine")
	put(filepath.Join(own, "package.json"), `{"name":"`+AgyTUIPackage+`","version":"0.1.0"}`)
	list := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
	for _, c := range []struct {
		name, entry, v string
		fails          error
		did            string
		again          bool
	}{
		{"old", `{"spec":"` + AgyTUIPackage + `@latest"}`, "0.1.117", nil, "upgrade " + AgyTUIPackage, false},
		{"old, npm out of reach", `{"spec":"` + AgyTUIPackage + `@latest"}`, "0.1.117", errors.New("no network"), "upgrade " + AgyTUIPackage, true},
		{"old, no automatic updates", `{"spec":"` + AgyTUIPackage + `@latest","autoUpdate":"` + plugin.AutoUpdateOff + `"}`, "0.1.117", nil, "raise " + AgyTUIPackage + " 0.1.118", false},
		{"old, off", `{"spec":"` + AgyTUIPackage + `@latest","off":true}`, "0.1.117", nil, "", false},
		{"old, pinned", `{"spec":"` + AgyTUIPackage + `@0.1.117"}`, "0.1.117", nil, "", false},
		{"a folder", `{"spec":"` + filepath.ToSlash(own) + `"}`, "0.1.117", nil, "", false},
		{"safe", `{"spec":"` + AgyTUIPackage + `@latest"}`, "0.1.118", nil, "", false},
		{"another's", `{"spec":"@magpie-community/opencode-zed-auth@latest"}`, "0.1.117", nil, "", false},
	} {
		put(list, `{"plugins":[`+c.entry+`]}`)
		at(c.v)
		did, fails = nil, c.fails
		again := raiseUnsafe(context.Background())
		if got := strings.Join(did, ", "); got != c.did || again != c.again {
			t.Errorf("%s: did %q, again %v; want %q, %v", c.name, got, again, c.did, c.again)
		}
	}
	// a list that can't be read is unknown, not one without them
	put(list, `{"plugins":[`)
	did = nil
	if again := raiseUnsafe(context.Background()); !again || len(did) != 0 {
		t.Errorf("an unreadable list: did %v, again %v; want nothing, and to try again", did, again)
	}
}
