package testenv

import (
	"os"
	"runtime"
	"testing"
)

// DenyRead takes away a file's permissions and returns the function that
// puts them back. Readers that remember a failed open need to see each
// change, even when the file's size and modification time stay the same.
func DenyRead(t *testing.T, path string) func() {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's mode keeps neither its owner on Windows nor root out")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mode := info.Mode().Perm()
	chmod := func(m os.FileMode) {
		t.Helper()
		// Before Linux 6.13, two changes in one clock tick can have
		// the same ctime. As in usage's log tests, wait for a new one.
		for was := changeStamp(t, path); ; {
			if err := os.Chmod(path, m); err != nil {
				t.Fatal(err)
			}
			if now := changeStamp(t, path); now == 0 || now != was {
				return
			}
			runtime.Gosched()
		}
	}
	t.Cleanup(func() { os.Chmod(path, mode) })
	chmod(0)
	return func() { chmod(mode) }
}
