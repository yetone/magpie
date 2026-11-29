package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// unreadablePluginList leaves plugins.json as a crash can (#1505): there,
// every byte zero, with no good .bak, so the plugins on it are unknown.
func unreadablePluginList(t *testing.T) string {
	t.Helper()
	claudeHome(t)
	list := plugin.ListPath()
	if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	return list
}

// A moved built-in's plugin is never added from a list that can't be
// read: keepMovedCurrent, at start and every hour, took it for not
// installed and added it, and the add saved a list of it alone, the
// user's other plugins gone (#8183).
func TestInstallPluginLeavesAListItCantRead(t *testing.T) {
	list := unreadablePluginList(t)
	oldAdd, oldUp := addPlugin, upgradePlugin
	t.Cleanup(func() { addPlugin, upgradePlugin = oldAdd, oldUp })
	var asked []string
	addPlugin = func(_ context.Context, spec string) (plugin.Entry, error) {
		asked = append(asked, "add "+spec)
		return plugin.Entry{Spec: spec}, nil
	}
	upgradePlugin = func(_ context.Context, name string) error {
		asked = append(asked, "upgrade "+name)
		return nil
	}
	err := installPlugin(context.Background(), "@magpie-community/opencode-qoder-auth", "0.2.80")
	if len(asked) != 0 {
		t.Fatalf("with plugins.json unreadable, installPlugin asked for %v", asked)
	}
	if !errors.Is(err, plugin.ErrListUnreadable) {
		t.Fatalf("installPlugin: %v, want ErrListUnreadable", err)
	}
	if b, _ := os.ReadFile(list); len(b) != 64 {
		t.Fatalf("plugins.json was written: %q", b)
	}
}

// Whether a move installed its plugin is unknown, never "no", when the
// list can't be read: taken as no, a failed move removed the user's own.
// A backup or a sync carries no list then, never an empty one, which a
// sync takes for every plugin removed.
func TestUnreadPluginListIsUnknown(t *testing.T) {
	unreadablePluginList(t)
	if had, err := pluginListed("@magpie-community/opencode-qoder-auth"); !errors.Is(err, plugin.ErrListUnreadable) {
		t.Fatalf("pluginListed: %v, %v, want ErrListUnreadable", had, err)
	}
	if es, err := Carried(true); !errors.Is(err, plugin.ErrListUnreadable) {
		t.Fatalf("Carried: %v, %v, want ErrListUnreadable", es, err)
	}
}

// isListed is pluginListed, failing the test when the list can't be read.
func isListed(t *testing.T, pkg string) bool {
	t.Helper()
	had, err := pluginListed(pkg)
	if err != nil {
		t.Fatal(err)
	}
	return had
}
