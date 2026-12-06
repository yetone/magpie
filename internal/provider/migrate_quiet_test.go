package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
