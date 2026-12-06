package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// cut is a swap ended between two of its steps.
type cut struct{}

// stepsCut wraps the swap's file steps (linkFile, renameFile, replaceStep,
// removeFile): each is checked with seen after it runs, and after the
// stop-th the swap ends for good, as a power cut or a shutdown that
// kills magpie ends it, leaving what is on disk then. It returns the
// number of steps taken.
func stepsCut(t *testing.T, stop int, seen func(step string)) *int {
	t.Helper()
	link, rename, replace, remove := linkFile, renameFile, replaceStep, removeFile
	t.Cleanup(func() { linkFile, renameFile, replaceStep, removeFile = link, rename, replace, remove })
	n := 0
	after := func(step string, err error) error {
		n++
		seen(fmt.Sprintf("%d %s (%v)", n, step, err))
		if n == stop {
			panic(cut{})
		}
		return err
	}
	linkFile = func(a, b string) error { return after("link "+filepath.Base(b), link(a, b)) }
	renameFile = func(a, b string) error { return after("rename "+filepath.Base(a), rename(a, b)) }
	replaceStep = func(a, b string) error { return after("replace "+filepath.Base(b), replace(a, b)) }
	removeFile = func(p string) error { return after("remove "+filepath.Base(p), remove(p)) }
	return &n
}

// ended runs f, a swap that may be cut.
func ended(f func()) (wasCut bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(cut); !ok {
				panic(r)
			}
			wasCut = true
		}
	}()
	f()
	return false
}

// xiaoyuZorro on X: a work computer shut down every evening, and in the
// morning magpie didn't start, magpie.exe.old and the download beside
// where magpie.exe had been. The update went in as magpie quit for the
// shutdown, and Windows ended magpie between moving the running exe aside
// and moving the new version in. Ended after any step, an update leaves
// a whole magpie.exe, the old version or the new, and the next start
// clears what is left aside.
func TestInstallBinaryEndedAtAnyStepLeavesAnExe(t *testing.T) {
	shortWaits(t)
	// how many steps an update takes, each one followed by a whole exe
	link, rename, replace, remove := linkFile, renameFile, replaceStep, removeFile
	exe, staged := rollbackFiles(t)
	steps := stepsCut(t, -1, func(step string) {
		if b, err := os.ReadFile(exe); err != nil || string(b) != "old version" && string(b) != "new version" {
			t.Errorf("after %s: magpie.exe is %q (%v)", step, b, err)
		}
	})
	if _, err := InstallBinaryAside(staged, exe); err != nil {
		t.Fatal(err)
	}
	wantInstallFile(t, exe, "new version")
	total := *steps
	if total == 0 {
		t.Fatal("no steps seen")
	}
	linkFile, renameFile, replaceStep, removeFile = link, rename, replace, remove

	for stop := 1; stop <= total; stop++ {
		t.Run(fmt.Sprint("ended after step ", stop), func(t *testing.T) {
			shortWaits(t)
			exe, staged := rollbackFiles(t)
			stepsCut(t, stop, func(string) {})
			if !ended(func() { InstallBinaryAside(staged, exe) }) {
				t.Fatalf("not ended after step %d", stop)
			}
			got, err := os.ReadFile(exe)
			if err != nil {
				t.Fatalf("no magpie.exe for the next login: %v", err)
			}
			if string(got) != "old version" && string(got) != "new version" {
				t.Fatalf("magpie.exe is %q", got)
			}
			// the next start, from magpie.exe: what was kept aside goes,
			// and a download not put in is there for the next try
			linkFile, renameFile, replaceStep, removeFile = os.Link, os.Rename, replaceFile, os.Remove
			RemoveOld(exe)
			if olds, _ := filepath.Glob(exe + ".old*"); len(olds) > 0 {
				t.Errorf("left after the next start: %v", olds)
			}
			_, serr := os.Stat(staged)
			if string(got) == "old version" && serr != nil {
				t.Errorf("the download not put in is gone: %v", serr)
			}
			if string(got) == "new version" && serr == nil {
				t.Error("the download put in is still there")
			}
		})
	}
}

// The same over a real running program, which Windows won't replace or
// remove: magpie.exe is there after every step, the new version goes in,
// and the running one keeps its second name until it has exited.
func TestInstallBinaryOverARunningExeKeepsItsPlace(t *testing.T) {
	ping := filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE")
	b, err := os.ReadFile(ping)
	if err != nil {
		t.Skip("no PING.EXE:", err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "magpie.exe")
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			cmd.Process.Kill()
			cmd.Wait()
		}
	}
	t.Cleanup(stop)
	if os.Remove(exe) == nil {
		t.Fatal("a running exe could be removed; the test proves nothing")
	}
	staged := filepath.Join(dir, "magpie.exe.new")
	os.WriteFile(staged, []byte("new version"), 0o755)
	stepsCut(t, -1, func(step string) {
		if _, err := os.Stat(exe); err != nil {
			t.Errorf("after %s: no magpie.exe: %v", step, err)
		}
	})
	old, err := InstallBinaryAside(staged, exe)
	if err != nil {
		t.Fatal(err)
	}
	wantInstallFile(t, exe, "new version")
	if got, _ := os.ReadFile(old); string(got) != string(b) {
		t.Fatalf("%s is not the running version", filepath.Base(old))
	}
	RemoveOld(exe) // may or may not go while it runs
	stop()
	RemoveOld(exe)
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s left once it exited: %v", filepath.Base(old), err)
	}
}

// A new version that didn't start goes back out over itself in one
// rename (putBack): magpie.exe is never missing on the way.
func TestPutBackKeepsTheExe(t *testing.T) {
	shortWaits(t)
	dir := t.TempDir()
	exe, old := filepath.Join(dir, "magpie.exe"), filepath.Join(dir, "magpie.exe.old")
	os.WriteFile(exe, []byte("new version"), 0o755)
	os.WriteFile(old, []byte("running version"), 0o755)
	stepsCut(t, -1, func(step string) {
		if _, err := os.Stat(exe); err != nil {
			t.Errorf("after %s: no magpie.exe: %v", step, err)
		}
	})
	if err := putBack(exe, old); err != nil {
		t.Fatal(err)
	}
	wantInstallFile(t, exe, "running version")
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old left: %v", err)
	}
}
