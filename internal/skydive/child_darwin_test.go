//go:build darwin && cgo && !nogui

package skydive

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

func init() {
	if playsEngine() {
		runtime.LockOSThread() // Main's is the main thread
	}
}

// An engine that answers for itself has magpie's own grants, and its orders
// come from whoever started it: it takes none. The app's, which answers to
// the app, runs until its stdin ends.
func TestEngineTakesNoOrdersOnItsOwn(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(start func(context.Context) ([]byte, error)) (string, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		out, err := start(ctx)
		return string(out), err
	}
	out, err := run(func(ctx context.Context) ([]byte, error) {
		return proc.CombinedOutputOwn(ctx, proc.CommandContext(ctx, exe, EngineCommand))
	})
	if err == nil || !strings.Contains(out, "started by the magpie app alone") {
		t.Errorf("one that answers for itself: %v, %q; want it to refuse", err, out)
	}
	if !proc.ChildrenAnswerToStarter() {
		t.Skip("what this process starts answers for itself however it is started (#4795)")
	}
	out, err = run(func(ctx context.Context) ([]byte, error) {
		return proc.CommandContext(ctx, exe, EngineCommand).CombinedOutput()
	})
	if err != nil || strings.Contains(out, "magpie app alone") {
		t.Errorf("one that answers to its starter: %v, %q; want it to run to the end of its stdin", err, out)
	}
}
