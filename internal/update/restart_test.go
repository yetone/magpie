package update

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// A restart that fails is an error, after what this magpie started has
// ended, and nothing ends the process later.
func TestRestartFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	// on the bubble's clock: a slow machine can't take the start past its time
	synctest.Test(t, func(t *testing.T) {
		wasExit := restartExit
		exited := make(chan int, 1)
		restartExit = func(c int) { exited <- c }
		t.Cleanup(func() { restartExit = wasExit })
		ended := false
		// exec.ErrNotFound on Windows, where a program is looked up by PATHEXT
		if err := Restart(missing, nil, os.Environ(), func() { ended = true }); !errors.Is(err, os.ErrNotExist) && !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("err %v", err)
		}
		if !ended {
			t.Fatal("what this magpie started wasn't ended first")
		}
		select {
		case <-exited:
			t.Fatal("ended the process after the error was given")
		case <-time.After(2 * restartStarts):
		}
	})
}

// A new version that doesn't start, nothing serving meanwhile, ends the
// process with an error in the log instead of waiting for good.
func TestRestartThatDoesntStartEnds(t *testing.T) {
	buf := logged(t)
	synctest.Test(t, func(t *testing.T) {
		wasExit, wasInto := restartExit, restartInto
		exited := make(chan int, 1)
		restartExit = func(c int) { exited <- c }
		var code int
		restartInto = func(string, []string, []string) error {
			code = <-exited
			return nil
		}
		t.Cleanup(func() { restartExit, restartInto = wasExit, wasInto })
		if err := Restart("the-new-one", nil, nil, func() {}); err != nil {
			t.Fatal(err)
		}
		if code != 1 || !strings.Contains(buf.String(), "the-new-one hasn't started") {
			t.Fatalf("ended with %d, log %q", code, buf.String())
		}
	})
}
