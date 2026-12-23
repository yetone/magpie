package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// keepMovedCurrent is an update no one asked for, as the hourly look's
// are: while the plugins answer requests it waits, since installing it
// restarts the plugin host and ends every plugin's sessions (a Discord
// user's Mistral Vibe cache hit rate). A move the user starts, or one
// whose plugin isn't installed, never waits.
func TestKeepMovedCurrentWaitsWhileInUse(t *testing.T) {
	claudeHome(t)
	real := installPlugin
	fakeMover(t)
	installPlugin = real
	movers["fakeco"].min = "0.2.0"
	if err := setMigration("fakeco", func(m *Migration) { m.State = MovePlugin }); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
	pkg := filepath.Join(plugin.Dir(), "node_modules", "fake")
	for _, f := range []struct{ path, body string }{
		{list, `{"plugins":[{"spec":"fake@latest"}]}`},
		{filepath.Join(pkg, "package.json"), `{"name":"fake","version":"0.1.5"}`},
	} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldUp := upgradePlugin
	t.Cleanup(func() { upgradePlugin = oldUp; plugin.UpdateGoes("fake") })
	var asked []string
	upgradePlugin = func(_ context.Context, name string) error {
		asked = append(asked, name)
		return nil
	}

	restore := plugin.InUseForTest(true)
	defer restore()
	keepMovedCurrent(context.Background())
	if len(asked) != 0 {
		t.Fatalf("a moved built-in's plugin was updated while the plugins were in use: %v", asked)
	}
	// the user's own move goes on
	asked = nil
	_ = installPlugin(context.Background(), "fake", "0.2.0")
	if strings.Join(asked, ",") != "fake" {
		t.Fatalf("an install someone asked for: upgraded %v, want fake", asked)
	}

	restore()
	restore = plugin.InUseForTest(false)
	asked = nil
	keepMovedCurrent(context.Background())
	if strings.Join(asked, ",") != "fake" {
		t.Fatalf("the plugins quiet: upgraded %v, want fake", asked)
	}
}

// A held update whose wait is over goes in. One that fails, npm out of
// reach, is tried again at the next look, not held from scratch; one that
// installs a version still below min replaced the host all the same, so it
// waits again before another try.
func TestKeepMovedCurrentTriesAFailedUpdateAgain(t *testing.T) {
	claudeHome(t)
	real := installPlugin
	fakeMover(t)
	installPlugin = real
	movers["fakeco"].min = "0.2.0"
	if err := setMigration("fakeco", func(m *Migration) { m.State = MovePlugin }); err != nil {
		t.Fatal(err)
	}
	config := filepath.Dir(plugin.Dir())
	pkg := filepath.Join(plugin.Dir(), "node_modules", "fake")
	held := filepath.Join(config, "plugin-holds.json")
	long := time.Now().Add(-13 * time.Hour).UTC().Format(time.RFC3339)
	for _, f := range []struct{ path, body string }{
		{filepath.Join(config, "plugins.json"), `{"plugins":[{"spec":"fake@latest"}]}`},
		{filepath.Join(pkg, "package.json"), `{"name":"fake","version":"0.1.5"}`},
		{held, `{"fake":"` + long + `"}`},
	} {
		if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldUp := upgradePlugin
	t.Cleanup(func() { upgradePlugin = oldUp; plugin.UpdateGoes("fake") })
	tries, fails := 0, errors.New("ECONNRESET")
	upgradePlugin = func(context.Context, string) error { tries++; return fails }
	defer plugin.InUseForTest(true)()

	keepMovedCurrent(context.Background())
	keepMovedCurrent(context.Background())
	if tries != 2 {
		t.Fatalf("an update held its 12 hours failed, and two looks tried it %d times, want 2: it was held from scratch", tries)
	}
	// npm answers with a version still below min
	fails = nil
	keepMovedCurrent(context.Background())
	keepMovedCurrent(context.Background())
	if tries != 3 {
		t.Fatalf("an update that installed too old a version was tried %d times, want 1: every look replaces the host", tries-2)
	}
}
