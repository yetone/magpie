package proc

import (
	"io"
	"os"
	"runtime"
	"testing"
	"time"
)

// initAt is read as the test binary initialises its packages, moments
// after the system recorded its start.
var initAt = time.Now()

// Started reads this process's start as the system recorded it: before
// its package init ran, and not long before (a loaded machine is slow to
// start a binary). A pid that isn't running errs.
func TestStarted(t *testing.T) {
	got, err := Started(os.Getpid())
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		if err != ErrNoStart {
			t.Fatalf("on %s: %v %v, want ErrNoStart", runtime.GOOS, got, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	// Linux's btime is whole seconds
	if got.After(initAt.Add(time.Second)) || got.Before(initAt.Add(-time.Minute)) {
		t.Fatalf("started %v, package init at %v", got, initAt)
	}
	if _, err := Started(1 << 30); err == nil {
		t.Fatal("a pid that isn't running: no error")
	}
}

// StartStamp tells two processes apart and says the same of one however
// often it is asked; a process that has ended has none, collected or not.
func TestStartStamp(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		if s := StartStamp(os.Getpid()); s != "" {
			t.Fatalf("on %s: %q", runtime.GOOS, s)
		}
		return
	}
	me := StartStamp(os.Getpid())
	if me == "" || me != StartStamp(os.Getpid()) {
		t.Fatalf("this process: %q, then %q", me, StartStamp(os.Getpid()))
	}
	if s := StartStamp(1 << 30); s != "" {
		t.Fatalf("a pid that isn't running: %q", s)
	}
	c := Command(os.Args[0], "-test.run=^TestStartStampChild$")
	c.Env = append(os.Environ(), "MAGPIE_START_STAMP=1")
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	child := StartStamp(c.Process.Pid)
	in.Close()
	if child == "" || child == me {
		t.Errorf("a child: %q, this process %q", child, me)
	}
	// ended, and not collected yet
	for end := time.Now().Add(30 * time.Second); StartStamp(c.Process.Pid) != ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Error("a child that ended still has a start")
			break
		}
	}
	c.Wait()
	if s := StartStamp(c.Process.Pid); s != "" && s == child {
		t.Errorf("a collected child: %q", s)
	}
}

// TestStartStampChild is TestStartStamp's child: it runs until its input
// ends.
func TestStartStampChild(t *testing.T) {
	if os.Getenv("MAGPIE_START_STAMP") == "" {
		t.Skip("run by TestStartStamp")
	}
	io.Copy(io.Discard, os.Stdin)
}
