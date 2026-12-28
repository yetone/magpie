package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// magpie plugin list says a plugin whose installed version has a hole is
// paused, why, and the version that ends it.
func TestPluginListSaysUnsafe(t *testing.T) {
	bun := testenv.Bun(t)
	groupsHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	t.Setenv("NO_COLOR", "1")
	t.Setenv("FAKE_ID", "agy-tui")
	t.Cleanup(plugin.Settle)
	const pkg = "@magpie-community/opencode-agy-tui-auth"
	src, err := os.ReadFile("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(plugin.Target(pkg), "index.js"), string(src))
	put(filepath.Join(settings.Dir(), "plugins.json"), `{"plugins":[{"spec":"`+pkg+`@latest"}]}`)
	for _, c := range []struct {
		v      string
		paused bool
	}{{"0.1.117", true}, {"0.1.118", false}} {
		put(filepath.Join(plugin.Target(pkg), "package.json"), `{"name":"`+pkg+`","version":"`+c.v+`","main":"index.js"}`)
		out, err := stdoutOf(t, func() error { return listPlugins(context.Background(), false) })
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, pkg) {
			t.Fatalf("the plugin isn't listed:\n%s", out)
		}
		if got := strings.Contains(out, "paused: "+pkg+" 0.1.117 "+plugin.UnsafeWords); got != c.paused {
			t.Errorf("%s installed: says it is paused %v, want %v:\n%s", c.v, got, c.paused, out)
		}
	}
}
