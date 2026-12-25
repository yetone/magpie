package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin host a test's request started ends with the test: still up as
// fresh's folders went, it wrote Bun's cache into the cache folder while it
// was removed, and the test failed with "directory not empty" (seen twice
// in whole runs, in DeepSeek fetch tests that never ask a plugin).
func TestFreshEndsItsPluginHost(t *testing.T) {
	bun := testenv.Bun(t)
	t.Run("a test that starts a host", func(t *testing.T) {
		fresh(t)
		t.Setenv("MAGPIE_BUN", bun)
		if err := plugin.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !plugin.Running() {
			t.Fatal("no plugin host is up: the test holds nothing")
		}
	})
	if plugin.Running() {
		t.Error("the plugin host outlived the test whose folders it runs in")
		plugin.Settle()
	}
}
