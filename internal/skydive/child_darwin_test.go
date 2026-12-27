//go:build darwin && cgo && !nogui

package skydive

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/farend"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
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
	if testenv.RanOffDrive(t) {
		return
	}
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
	began := time.Now()
	out, err = run(func(ctx context.Context) ([]byte, error) {
		return proc.CommandContext(ctx, exe, EngineCommand).CombinedOutput()
	})
	// It ran, and gave up on a macOS too busy to let it go (childEnd): a
	// refusal ends at once.
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && out == "" && time.Since(began) >= childEnd {
		err = nil
	}
	if err != nil || strings.Contains(out, "magpie app alone") {
		t.Errorf("one that answers to its starter: %v, %q; want it to run to the end of its stdin", err, out)
	}
}

// The engine's own app does what it is told by a magpie that its own team
// signed, and that nobody put code into.
func TestOwnEngineTakesMagpiesOrdersAlone(t *testing.T) {
	good := farend.Far{PID: 7, Hardened: true}
	for _, c := range []struct {
		name, team string
		far        farend.Far
		err        error
		asked, ok  bool
	}{
		{name: "the app", team: "AB12CD34EF", far: good, asked: true, ok: true},
		{name: "another program", team: "AB12CD34EF", far: good, err: farend.ErrNotIt, asked: true},
		{name: "a magpie others can put code into", team: "AB12CD34EF", far: farend.Far{PID: 7}, asked: true},
		{name: "an engine nobody signed", far: good},
		{name: "a team that is more than a name", team: `A" or anchor apple or certificate leaf[subject.OU] = "B`, far: good},
	} {
		asked := ""
		err := magpieOrders(5, c.team, func(fd int, want string) (farend.Far, error) {
			if fd != 5 {
				t.Errorf("%s: looked at fd %d", c.name, fd)
			}
			asked = want
			return c.far, c.err
		})
		if (err == nil) != c.ok || c.err != nil && !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
		if (asked != "") != c.asked {
			t.Errorf("%s: asked for %q", c.name, asked)
		}
		if want := `anchor apple generic and identifier "com.yetone.magpie" and certificate leaf[subject.OU] = "AB12CD34EF"`; c.asked && asked != want {
			t.Errorf("%s: asked for %q, want %q", c.name, asked, want)
		}
	}
	// this binary is signed by no team: as the engine's app it refuses
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if out, err := proc.CommandContext(ctx, exe, "own").CombinedOutput(); err == nil || !strings.Contains(string(out), "started by the magpie app alone: this copy isn't signed") {
		t.Errorf("an unsigned one: %v, %q", err, out)
	}
}
