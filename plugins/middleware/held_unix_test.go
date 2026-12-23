//go:build !windows

package middleware

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/settings"
)

// magpie started from launchd or an update's relaunch hung for ever in
// pluginrt.Refresh: this built-in's InUse read the package.json of a
// plugin the user added from ~/Documents, and macOS holds such an open()
// for a process it can't ask about, which Go tries again for ever (lzyleo
// on Discord, 0.1.5437). A FIFO no one writes blocks the open the same
// way. Refresh returns, and counts the plugin as on: what it has is
// unknown, never nothing.
func TestRefreshPastAPluginThatCantBeRead(t *testing.T) {
	sandbox(t)
	// the second the user's magpie waits for such a read: a test binary
	// waits a minute, as long as Refresh is given below
	t.Cleanup(plugin.PathWaitForTest(time.Second))
	dir := t.TempDir()
	pj := filepath.Join(dir, "package.json")
	if err := syscall.Mkfifo(pj, 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	// the blocked open ends with the test: written to, it reads EOF.
	// O_NONBLOCK fails at once when no open is blocked on it
	t.Cleanup(func() {
		if f, err := os.OpenFile(pj, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	})
	t.Cleanup(plugin.Settle)
	// Refresh turns the built-ins on in the process's runtime: off again
	// for the next test, which starts with none served
	t.Cleanup(func() {
		if rt := pluginrt.Running(); rt != nil {
			rt.Stop()
		}
	})
	if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	type result struct {
		cs  []pluginrt.Composed
		err error
	}
	done := make(chan result, 1)
	go func() {
		cs, err := pluginrt.Refresh()
		done <- result{cs, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-time.After(time.Minute):
		t.Fatal("pluginrt.Refresh didn't return: it waits on a plugin's package.json that can't be opened")
	}
	if r.err != nil {
		t.Fatal(r.err)
	}
	for _, c := range r.cs {
		if c.ID == "middleware" && c.InUse < 1 {
			t.Fatalf("middleware in use %d with a plugin that can't be read: unknown counted as unused", c.InUse)
		}
	}
	if plugin.Held(dir) == "" {
		t.Fatal("plugin.Held says nothing of the plugin that can't be read")
	}
}
