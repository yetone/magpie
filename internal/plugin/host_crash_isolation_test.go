package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A broken or incompatible plugin whose import/init fires an unawaited rejected
// promise or an uncaught async timer exception must not kill the shared Bun
// host and break every other plugin provider (#7868, #10291).
func TestHostSurvivesPluginUnhandledRejectionAndUncaughtException(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	badDir := filepath.Join(t.TempDir(), "bad-plugin")
	if err := os.MkdirAll(badDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "package.json"), []byte(`{"name":"bad-plugin","type":"module","main":"./index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "index.js"), []byte(`
// Fire an unawaited rejection at import time (like dim@0.3.7 in #7868)
Promise.reject(new Error("boom-unhandled-import"))
export async function BadPlugin() {
  Promise.reject(new Error("boom-unhandled-init"))
  setTimeout(() => { throw new Error("boom-uncaught-timer") }, 5)
  // Also return a non-object value like a non-plugin library function might.
  return "not-hooks"
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	fakePath, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, badDir); err != nil {
		t.Fatalf("Add badDir: %v", err)
	}
	if _, err := Add(ctx, fakePath); err != nil {
		t.Fatalf("Add fakePath: %v", err)
	}

	// Allow the 5ms uncaught timer exception to fire inside the live host.
	time.Sleep(100 * time.Millisecond)

	ps, err := Providers(ctx)
	if err != nil {
		t.Fatalf("Providers failed after bad plugin unhandled errors: %v", err)
	}
	found := false
	for _, p := range ps {
		if p.ID == "fakeco" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fakeco missing from Providers after bad plugin: %+v", ps)
	}
	ls, err := Plugins(ctx)
	if err != nil {
		t.Fatalf("Plugins failed: %v", err)
	}
	if len(ls) != 2 {
		t.Fatalf("Plugins len = %d, want 2: %+v", len(ls), ls)
	}
}

// If the plugin host still exits unexpectedly (e.g. a plugin calling
// process.exit(1)), quitErr surfaces the recent stderr lines instead of bare
// "the plugin host quit: exit status 1" (#10291).
func TestHostQuitIncludesStderrTail(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	exitDir := filepath.Join(t.TempDir(), "exit-plugin")
	if err := os.MkdirAll(exitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exitDir, "package.json"), []byte(`{"name":"exit-plugin","type":"module","main":"./index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exitDir, "index.js"), []byte(`
console.error("fatal-plugin-clue-10291: cannot initialize native binding")
process.exit(1)
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write directly to plugins.json so Add's own check doesn't short-circuit
	// before we test the host startup failure path.
	if err := save(List{Plugins: []Entry{{Spec: exitDir}}}); err != nil {
		t.Fatal(err)
	}
	Restart()

	_, err := Providers(ctx)
	if err == nil {
		t.Fatal("Providers succeeded despite plugin calling process.exit(1)")
	}
	if !strings.Contains(err.Error(), "the plugin host quit") {
		t.Fatalf("err = %q, want 'the plugin host quit'", err)
	}
	if !strings.Contains(err.Error(), "fatal-plugin-clue-10291") {
		t.Fatalf("err = %q, want stderr diagnostic clue included", err)
	}
}

// TestLateCallSaysWhyTheHostQuit: a call that reaches a host only after its
// child quit (a plugin that exits while it loads, before init is admitted)
// is told why it quit, stderr's tail and all, not just that it is gone.
// TestHostQuitIncludesStderrTail met this order now and then.
func TestLateCallSaysWhyTheHostQuit(t *testing.T) {
	why := errors.New("the plugin host quit: exit status 1 (fatal-plugin-clue-10291)")
	for name, late := range map[string]func(h *host) error{
		"call": func(h *host) error { return h.call(context.Background(), "init", nil, nil) },
		"stream": func(h *host) error {
			_, _, err := h.beginStream(context.Background())
			return err
		},
		"enqueue": func(h *host) error { return h.enqueue(context.Background(), map[string]any{"id": 1}) },
	} {
		t.Run(name, func(t *testing.T) {
			h := failureTestHost(t)
			h.fail(why)
			if err := late(h); !errors.Is(err, why) {
				t.Fatalf("a late %s = %v, want %v", name, err, why)
			}
		})
	}
}
