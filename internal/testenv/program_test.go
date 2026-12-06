package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A program Program writes runs what it was given; when its test ends, the
// file goes back to the pool and the next test's program is that same
// file, which macOS has let run already. A file that was there before, such
// as a stand-in TestMain made, stays when the test that wrote over it ends.
func TestProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	t.Cleanup(RemovePrograms) // this package has no TestMain to do it
	var first os.FileInfo
	t.Run("first", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "fake")
		Program(t, p, "#!/bin/sh\necho one \"$@\"\n")
		if out, err := exec.Command(p, "a").Output(); err != nil || string(out) != "one a\n" {
			t.Fatalf("ran: %q %v", out, err)
		}
		// written again within the test, over a file left at another
		// mode: the new script runs, at 0755
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
		Program(t, p, []byte("#!/bin/sh\necho two\n"))
		if out, err := exec.Command(p).Output(); err != nil || string(out) != "two\n" {
			t.Fatalf("ran again: %q %v", out, err)
		}
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o755 {
			t.Fatalf("mode: %v %v", fi, err)
		}
		first = fi
	})
	p := filepath.Join(t.TempDir(), "next")
	Program(t, p, "#!/bin/sh\necho next\n")
	if out, err := exec.Command(p).Output(); err != nil || string(out) != "next\n" {
		t.Fatalf("the next test's program: %q %v", out, err)
	}
	fi, _ := os.Stat(p)
	if runtime.GOOS == "darwin" && !os.SameFile(first, fi) {
		t.Fatal("the next test's program is a new file, which macOS checks before its first run")
	}

	standIn := filepath.Join(t.TempDir(), "stand-in")
	if err := WriteProgram(standIn, "#!/bin/sh\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	t.Run("over a stand-in", func(t *testing.T) {
		Program(t, standIn, "#!/bin/sh\necho test\n")
	})
	if out, _ := exec.Command(standIn).Output(); string(out) != "test\n" {
		t.Fatalf("a stand-in written over is gone or changed back: %q", out)
	}

	if err := WriteProgram(filepath.Join(t.TempDir(), "bin"), "MZ"); err == nil {
		t.Fatal("a binary written as a script")
	}
}

// A first run that never ends (macOS' check of a new executable, stuck
// under load) is killed at firstLimit and is an error, so neither a test
// nor RemovePrograms' wait on the stand-ins sits on it until the binary is
// killed (#5267).
func TestFirstRunThatNeverEndsIsLetGo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	old := firstLimit
	firstLimit = 300 * time.Millisecond
	t.Cleanup(func() { firstLimit = old })
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	p := filepath.Join(dir, "stuck")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho $$ > "+pidFile+"\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := firstRun(p)
	if err == nil || !strings.Contains(err.Error(), "#5267") {
		t.Fatalf("a run that never ends: %v", err)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("let go after %v", d)
	}
	// and it was killed: the process the script became is gone
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Skipf("the script never got to write its pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		proc, err := os.FindProcess(pid)
		if err != nil || proc.Signal(syscall.Signal(0)) != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pid %d still running", pid)
		}
	}
}

// A stand-in written over right after StandIns made it never runs the
// script written over it: on macOS StandIns runs each stand-in once in the
// background, and a run that started after the test wrote its own fake
// there ran that fake, which a fake recording its runs logged as a call
// (seen as #8274's test going red 4 of 15 on macOS).
func TestStandInWrittenOverRunsNoWarmUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	t.Cleanup(RemovePrograms)
	for i := range 30 {
		bin := t.TempDir()
		if err := StandIns(bin, []string{"claude", "codex", "devin", "grok"}); err != nil {
			t.Fatal(err)
		}
		ran := filepath.Join(t.TempDir(), "ran")
		Program(t, filepath.Join(bin, "claude"), "#!/bin/sh\nprintf ran >> '"+ran+"'\n")
		warming.Wait()
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("round %d: the background warm-up ran the test's own fake", i)
		}
	}
}
