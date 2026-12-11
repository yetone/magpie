package gui

import (
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"testing"
)

// tempHome is t.TempDir for a test's HOME, and when the folder can't be
// removed at the test's end (#7638, #7626: "directory not empty" on
// macOS CI, never once in package runs on mote) the test's log says
// what was left in it and every goroutine still running: something the
// test started outlived it and wrote there, and the probes that found
// #7611's and #7232's writers were such a dump.
func tempHome(t *testing.T) string {
	t.Helper()
	var d string
	// registered before t.TempDir, so it runs after the removal t.TempDir
	// registers (cleanups run last-registered first)
	t.Cleanup(func() {
		if d == "" {
			return
		}
		if _, err := os.Lstat(d); err != nil {
			return // removed
		}
		t.Log(leftIn(d))
	})
	d = t.TempDir()
	return d
}

// leftIn says what is in dir and which goroutines are running.
func leftIn(dir string) string {
	var b strings.Builder
	b.WriteString("left in the test's HOME:\n")
	filepath.Walk(dir, func(p string, fi os.FileInfo, _ error) error {
		if fi != nil && p != dir {
			b.WriteString("  " + p + " " + fi.ModTime().Format("15:04:05.000000") + "\n")
		}
		return nil
	})
	b.WriteString("goroutines running:\n")
	pprof.Lookup("goroutine").WriteTo(&b, 2)
	return b.String()
}
