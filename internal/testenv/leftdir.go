package testenv

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// TempDir is t.TempDir with a cleanup that names what is left when the
// folder can't be removed. testing's own cleanup says only "directory not
// empty", and that red has come back one test at a time, in
// internal/gateway (#9282, #9243, #9255, #7603, #4989) and internal/agent,
// with its writer never named. Here a failed removal lists every file
// still under the folder, with its age, and every goroutine that runs
// magpie code at that moment, so the next red names the writer instead
// of a path.
//
// Only a removal that fails is named. A writer that writes nothing while
// the folder is taken away, and makes it again later, isn't seen here, as
// it isn't by t.TempDir.
//
// Windows keeps t.TempDir: testing retries its removal there while
// another process still holds a file, and a plain RemoveAll doesn't.
func TempDir(t testing.TB) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return t.TempDir()
	}
	return tempDir(t, os.RemoveAll)
}

// tempDir is TempDir with the removal given, so a test can have a late
// write land inside it.
func tempDir(t testing.TB, removeAll func(string) error) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "magpietest")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		err := removeAll(dir)
		if err == nil {
			return
		}
		ended := time.Now()
		left := leftFiles(dir, ended)
		stacks := magpieStacks()
		// Removed the second time, the red is still a red: a test's folder
		// written after the test is the bug this names.
		os.RemoveAll(dir)
		t.Errorf("removing %s after the test: %v\nleft in it:\n%s\ngoroutines in magpie code:\n%s", dir, err, left, stacks)
	})
	return dir
}

// leftFiles lists what is under dir, each with how long before now it was
// last written, the first 30 by name.
func leftFiles(dir string, now time.Time) string {
	var rows []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		info, ierr := d.Info()
		if ierr != nil {
			rows = append(rows, fmt.Sprintf("  %s (%v)", rel, ierr))
			return nil
		}
		kind := ""
		if d.IsDir() {
			kind = "/"
		}
		rows = append(rows, fmt.Sprintf("  %s%s  written %s before", rel, kind, now.Sub(info.ModTime()).Round(time.Microsecond)))
		return nil
	})
	if len(rows) == 0 {
		return "  (nothing: the entry was gone again by the time it was listed)"
	}
	sort.Strings(rows)
	if len(rows) > 30 {
		rows = append(rows[:30], fmt.Sprintf("  … and %d more", len(rows)-30))
	}
	return strings.Join(rows, "\n")
}

// magpieStacks is every goroutine whose stack runs magpie's own code,
// leaving out the testing runner's.
func magpieStacks() string {
	buf := make([]byte, 8<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var keep []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "github.com/yetone/magpie/") && !strings.Contains(g, "testenv.magpieStacks") {
			keep = append(keep, g)
		}
	}
	if len(keep) == 0 {
		return "  (none)"
	}
	return strings.Join(keep, "\n\n")
}
