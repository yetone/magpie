package testenv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// cleanupTB is a testing.TB whose cleanups run when the test says, and
// whose errors are kept to read.
type cleanupTB struct {
	testing.TB
	cleanups []func()
	errs     []string
}

func (c *cleanupTB) Helper()                   {}
func (c *cleanupTB) Cleanup(f func())          { c.cleanups = append(c.cleanups, f) }
func (c *cleanupTB) Errorf(f string, a ...any) { c.errs = append(c.errs, fmt.Sprintf(f, a...)) }
func (c *cleanupTB) end() {
	for i := len(c.cleanups) - 1; i >= 0; i-- {
		c.cleanups[i]()
	}
}

// lateWriter writes a file into dir each time it is asked and answers when
// it is there, until write is closed: a goroutine a test started and never
// waited for.
func lateWriter(dir string, write <-chan struct{}, wrote chan<- error) {
	defer close(wrote)
	for i := 0; ; i++ {
		if _, ok := <-write; !ok {
			return
		}
		err := os.MkdirAll(filepath.Join(dir, "magpie"), 0o755)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, "magpie", fmt.Sprintf("late-%d", i)), []byte("x"), 0o644)
		}
		wrote <- err
	}
}

// A folder still written into after its test names the files left and
// the goroutine writing them; an idle one is removed with nothing said.
func TestTempDirNamesALateWriter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps t.TempDir")
	}
	idle := &cleanupTB{TB: t}
	dir := TempDir(idle)
	os.WriteFile(filepath.Join(dir, "kept"), []byte("x"), 0o644)
	idle.end()
	if len(idle.errs) != 0 {
		t.Fatalf("an idle folder: %v", idle.errs)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("an idle folder is left: %v", err)
	}

	// os.RemoveAll empties the folder, then removes it, and fails when a
	// write lands between the two. A writer left to the scheduler can miss
	// that moment every time on a busy machine, and the folder is then
	// really gone, with nothing to name. So the removal here takes the same
	// two steps and has the write made between them.
	write, wrote := make(chan struct{}), make(chan error)
	late := func() error { write <- struct{}{}; return <-wrote }
	busy := &cleanupTB{TB: t}
	dir = tempDir(busy, func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
		if err := late(); err != nil {
			return err
		}
		return os.Remove(dir)
	})
	go lateWriter(dir, write, wrote)
	if err := late(); err != nil {
		t.Fatal(err)
	}
	busy.end()
	close(write)
	<-wrote
	got := strings.Join(busy.errs, "\n")
	for _, want := range []string{"directory not empty", "left in it:", "  magpie/  written ", "  magpie/late-1  written ", "testenv.lateWriter"} {
		if !strings.Contains(got, want) {
			t.Errorf("the red lacks %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is left after its red: %v", err)
	}
}

// What TempDir removes with by itself is named when it fails too.
func TestTempDirNamesWhatCantBeRemoved(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't empty")
	}
	c := &cleanupTB{TB: t}
	dir := TempDir(c)
	held := filepath.Join(dir, "held")
	if err := os.Mkdir(held, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(held, "kept"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(held, 0o555); err != nil {
		t.Fatal(err)
	}
	c.end()
	os.Chmod(held, 0o755)
	os.RemoveAll(dir)
	if got := strings.Join(c.errs, "\n"); !strings.Contains(got, "  held/kept  written ") {
		t.Errorf("a folder that couldn't be removed isn't named:\n%s", got)
	}
}
