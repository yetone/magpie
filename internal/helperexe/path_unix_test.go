//go:build darwin || linux

package helperexe

import (
	"os/exec"
	"strings"
	"testing"
)

// Path is the program written and runnable, or "" for a build without it.
func TestPathIsRunnable(t *testing.T) {
	ob, os_ := bin, sum
	t.Cleanup(func() { bin, sum = ob, os_ })
	t.Setenv("TMPDIR", t.TempDir())
	bin, sum = nil, ""
	if p := Path(); p != "" {
		t.Fatalf("a build without the program: %q", p)
	}
	bin, sum = fakeBin("hello from the small program")
	p := Path()
	if p == "" {
		t.Fatal("no path")
	}
	out, err := exec.Command(p).Output()
	if err != nil || strings.TrimSpace(string(out)) != "hello from the small program" {
		t.Fatalf("ran %s: %q, %v", p, out, err)
	}
}
