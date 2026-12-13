package testenv

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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

// lateWriter keeps writing into dir until stop is closed, as a goroutine
// a test started and never waited for does.
func lateWriter(dir string, stop chan struct{}, wrote chan struct{}) {
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		default:
		}
		os.MkdirAll(filepath.Join(dir, "magpie"), 0o755)
		os.WriteFile(filepath.Join(dir, "magpie", fmt.Sprintf("late-%d", i)), []byte("x"), 0o644)
		if i == 10 {
			close(wrote)
		}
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

	// RemoveAll could win the race against the writer now and then; it
	// lost on the first try in every run on macOS and Linux, so 20 tries
	// that all end without a red are the report gone missing.
	for try := 0; try < 20; try++ {
		busy := &cleanupTB{TB: t}
		dir := TempDir(busy)
		stop, wrote := make(chan struct{}), make(chan struct{})
		go lateWriter(dir, stop, wrote)
		select {
		case <-wrote:
		case <-time.After(10 * time.Second):
			t.Fatal("the writer never wrote")
		}
		busy.end()
		close(stop)
		os.RemoveAll(dir)
		if len(busy.errs) == 0 {
			continue
		}
		t.Logf("red on try %d", try+1)
		got := strings.Join(busy.errs, "\n")
		// the folder the writer writes into, not one of its files: the
		// listing can come after RemoveAll took the late-N files out and
		// before the next is written, and see only magpie/ (#10043)
		for _, want := range []string{"left in it:", "  magpie/", "written ", "testenv.lateWriter"} {
			if !strings.Contains(got, want) {
				t.Fatalf("the red lacks %q:\n%s", want, got)
			}
		}
		return
	}
	t.Fatal("a folder written into after its test was removed with nothing said, 20 times")
}
