package library

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
)

func writeCodexConfig(t *testing.T, dir, body string, at time.Time) {
	t.Helper()
	p := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func codexPluginOn(t *testing.T, a *agent.Agent) (bool, map[string]any) {
	t.Helper()
	_, plugins, err := ctxCodexRead(a)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := plugins["x@m"].(map[string]any)
	return ok && p["enabled"] != false, plugins
}

// config.toml is parsed once while it stays as it is, and again when it
// changes.
func TestCodexConfigReadOncePerChange(t *testing.T) {
	dir := t.TempDir()
	a := &agent.Agent{Dir: dir}
	old := time.Now().Add(-time.Hour)
	writeCodexConfig(t, dir, "[plugins.\"x@m\"]\nenabled = true\n", old)
	on, first := codexPluginOn(t, a)
	_, again := codexPluginOn(t, a)
	if !on || reflect.ValueOf(first).Pointer() != reflect.ValueOf(again).Pointer() {
		t.Fatalf("on %v; parsed again for the same file", on)
	}
	writeCodexConfig(t, dir, "[plugins.\"x@m\"]\nenabled = false\n", old.Add(time.Minute))
	if on, _ := codexPluginOn(t, a); on {
		t.Fatal("a changed config.toml read as before")
	}
}

// A file written again as long as before, with a time its clock can't
// tell from the last, is read again while that time is recent.
func TestCodexConfigReadSameLookRecent(t *testing.T) {
	dir := t.TempDir()
	a := &agent.Agent{Dir: dir}
	at := time.Now().Add(-codexReadSettled / 4)
	writeCodexConfig(t, dir, "[plugins.\"x@m\"]\nenabled = 1\n", at)
	if on, _ := codexPluginOn(t, a); !on {
		t.Fatal("not on")
	}
	writeCodexConfig(t, dir, "[plugins.\"y@m\"]\nenabled = 1\n", at)
	if on, _ := codexPluginOn(t, a); on {
		t.Fatal("a rewrite of the same length and time read as before")
	}
}
