package testenv

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// RanOffDrive is for a test that starts its own binary as a program that
// answers for itself (proc.CombinedOutputOwn, proc.StartOwn). When the binary
// is on another volume than the temporary folder, an external drive as a
// rule, it runs the test again from a copy in that folder, reports how that
// went and says true: the test is done. macOS asks the user before a program
// that answers for itself may read a removable volume, be it for its own file
// or its starter's, and it hangs where no one is there to answer.
func RanOffDrive(t *testing.T) bool {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var a, b syscall.Stat_t
	if err := syscall.Stat(exe, &a); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Stat(dir, &b); err != nil {
		t.Fatal(err)
	}
	if a.Dev == b.Dev {
		return false
	}
	path := filepath.Join(dir, filepath.Base(exe))
	if err := copyProgram(path, exe); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(path, "-test.run=^"+t.Name()+"$", "-test.v", "-test.timeout=2m").CombinedOutput()
	switch {
	case err != nil:
		t.Errorf("from %s: %v\n%s", path, err, out)
	case strings.Contains(string(out), "--- SKIP: "+t.Name()):
		t.Skipf("from %s:\n%s", path, out)
	case !strings.Contains(string(out), "--- PASS: "+t.Name()):
		t.Errorf("from %s it didn't run:\n%s", path, out)
	}
	return true
}

func copyProgram(to, from string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}
