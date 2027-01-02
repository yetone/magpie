package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// Another user's processes are listed too (root's launchd), and a program
// moved while it runs is given where it lies now.
func TestExePathsFollowsAMove(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	was, is := filepath.Join(dir, "was"), filepath.Join(dir, "is")
	if b, err := exec.Command("cp", self, was).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, b)
	}
	c := exec.Command(was, "-test.run=^TestExePathsHelper$")
	c.Env = append(os.Environ(), "MAGPIE_TEST_EXE_PATHS=1")
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); c.Process.Kill(); c.Wait() }()
	if _, err := out.Read(make([]byte, 1)); err != nil { // it runs: macOS has checked the file
		t.Fatal(err)
	}
	if err := os.Rename(was, is); err != nil {
		t.Fatal(err)
	}
	got, err := ExePaths()
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{"/sbin/launchd": true, is: true, was: false} {
		if slices.Contains(got, p) != want {
			t.Errorf("%s among the %d files processes run: %v, want %v", p, len(got), !want, want)
		}
	}
}

func TestExePathsHelper(t *testing.T) {
	if os.Getenv("MAGPIE_TEST_EXE_PATHS") == "" {
		t.Skip("the process TestExePathsFollowsAMove moves the program of")
	}
	os.Stdout.Write([]byte("."))
	os.Stdin.Read(make([]byte, 1)) // until the test ends, or its process does
}
