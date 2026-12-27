package update

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A restart that fails is an error, after what this magpie started has
// ended, and nothing ends the process later.
func TestRestartFails(t *testing.T) {
	was, wasExit := restartStarts, restartExit
	exited := make(chan int, 1)
	restartStarts, restartExit = 50*time.Millisecond, func(c int) { exited <- c }
	t.Cleanup(func() { restartStarts, restartExit = was, wasExit })
	ended := false
	missing := filepath.Join(t.TempDir(), "missing")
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
	case <-time.After(200 * time.Millisecond):
	}
}

// A new version that doesn't start, nothing serving meanwhile, ends the
// process with an error in the log instead of waiting for good.
func TestRestartThatDoesntStartEnds(t *testing.T) {
	was, wasExit, wasInto := restartStarts, restartExit, restartInto
	exited := make(chan int, 1)
	restartStarts, restartExit = 50*time.Millisecond, func(c int) { exited <- c }
	var code int
	restartInto = func(string, []string, []string) error {
		code = <-exited
		return nil
	}
	t.Cleanup(func() { restartStarts, restartExit, restartInto = was, wasExit, wasInto })
	buf := logged(t)
	if err := Restart("the-new-one", nil, nil, func() {}); err != nil {
		t.Fatal(err)
	}
	if code != 1 || !strings.Contains(buf.String(), "the-new-one hasn't started") {
		t.Fatalf("ended with %d, log %q", code, buf.String())
	}
}
