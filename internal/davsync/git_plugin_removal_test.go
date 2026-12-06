package davsync

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/plugin"
)

// Both snapshots still contain the Git plugin when only its pin or address
// changes. Preview and sync must keep it, then propagate a real uninstall
// (#8847, sabercomo).
func TestSyncGitPluginSpecs(t *testing.T) {
	const repo = "git+file:///tmp/fixture-repo"
	const pin = "0123456789012345678901234567890123456789"
	for _, tc := range []struct {
		name, local, remote string
	}{
		{"pinned there", repo, repo + "#" + pin},
		{"pinned here", repo + "#" + pin, repo},
		{"equivalent GitHub address", "sabercomo/magpie-workbuddy-plus", "github:sabercomo/magpie-workbuddy-plus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, cfg := scopeServer(t)
			cfg.Keys, cfg.Agents = false, false
			newComputer(t).use(t)
			setPlugins(t, tc.local)
			if err := os.MkdirAll(plugin.Dir(), 0o700); err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(map[string]any{"dependencies": map[string]string{"fixture-addon": tc.local}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(plugin.Dir(), "package.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			oldAdd, oldRemove := addPlugins, removePlugin
			t.Cleanup(func() { addPlugins, removePlugin = oldAdd, oldRemove })
			// Bun installation is outside this test. The plugin is already
			// registered here, and sync's decision to remove it is observed.
			addPlugins = func([]plugin.Entry) ([]string, map[string]string) { return nil, nil }
			var removed []string
			removePlugin = func(name string) error {
				removed = append(removed, name)
				setPlugins(t, slices.DeleteFunc(pluginsHere(), func(s string) bool { return plugin.Name(s) == name })...)
				return nil
			}
			now := func() {
				t.Helper()
				if err := Now(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			publish := func(specs ...string) {
				t.Helper()
				bundle := serverBundle(t, fake)
				entries := []plugin.Entry{}
				for _, spec := range specs {
					entries = append(entries, plugin.Entry{Spec: spec})
				}
				bundle.Plugins = &entries
				data, err := backup.Seal(bundle, cfg.Passphrase)
				if err != nil {
					t.Fatal(err)
				}
				fake.mu.Lock()
				defer fake.mu.Unlock()
				fake.n++
				fake.files[serverFile], fake.etags[serverFile] = data, fmt.Sprintf(`"%d"`, fake.n)
			}
			if err := Configure(cfg); err != nil {
				t.Fatal(err)
			}
			now()
			if got := loadState().Plugins; !slices.Equal(got, []string{"fixture-addon"}) {
				t.Fatalf("initial shared plugins = %v, want fixture-addon", got)
			}

			publish(tc.remote)
			plan, err := Preview(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.PluginsGone) != 0 {
				t.Fatalf("a different spec for the same repository plans removal: %v", plan.PluginsGone)
			}
			now()
			if got := pluginsHere(); !slices.Equal(got, []string{tc.local}) || len(removed) != 0 {
				t.Fatalf("after spec change, plugins %v, removed %v, want the installed plugin kept", got, removed)
			}
			if got := loadState().Plugins; !slices.Equal(got, []string{"fixture-addon"}) {
				t.Fatalf("shared plugins after spec change = %v, want fixture-addon", got)
			}

			publish()
			plan, err = Preview(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(plan.PluginsGone, []string{"fixture-addon"}) {
				t.Fatalf("real uninstall plans %v, want fixture-addon removed", plan.PluginsGone)
			}
			now()
			if got := pluginsHere(); len(got) != 0 || !slices.Equal(removed, []string{"fixture-addon"}) {
				t.Fatalf("after uninstall, plugins %v, removed %v, want fixture-addon removed once", got, removed)
			}
		})
	}
}
