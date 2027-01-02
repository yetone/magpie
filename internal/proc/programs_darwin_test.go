package proc

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestProgramsChild is the program TestPrograms looks for: it says it runs,
// and waits to be ended.
func TestProgramsChild(t *testing.T) {
	if os.Getenv("MAGPIE_PROGRAMS_CHILD") == "" {
		t.Skip("run by TestPrograms")
	}
	fmt.Println("up")
	time.Sleep(time.Minute)
}

// A program is found by its name, with its parent and its whole command
// line, spaces in it too, and no longer once it ended. One that only names
// it in its arguments isn't it.
func TestPrograms(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const name = "Magpie Programs Test" // longer than the 16 bytes the kernel keeps
	run := func(program string, arg ...string) *exec.Cmd {
		t.Helper()
		c := exec.Command(program, append([]string{"-test.run=^TestProgramsChild$", "--"}, arg...)...)
		c.Env = append(os.Environ(), "MAGPIE_PROGRAMS_CHILD=1")
		out, err := c.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Process.Kill(); c.Wait() })
		if line, err := bufio.NewReader(out).ReadString('\n'); line != "up\n" {
			t.Fatalf("it said %q: %v", line, err)
		}
		return c
	}
	named := filepath.Join(t.TempDir(), name)
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(named, b, 0o755); err != nil {
		t.Fatal(err)
	}
	child := run(named, "--user-data-dir=/Users/me/Application Support/x", "--last")
	other := run(self, named)
	find := func() *Program {
		t.Helper()
		ps, err := Programs("Magpie Prog")
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(ps, func(p Program) bool { return p.PID == other.Process.Pid }) {
			t.Error("found one that only names it")
		}
		if i := slices.IndexFunc(ps, func(p Program) bool { return p.PID == child.Process.Pid }); i >= 0 {
			return &ps[i]
		}
		return nil
	}
	p := find()
	if p == nil {
		t.Fatal("not found")
	}
	if want := named + " -test.run=^TestProgramsChild$ -- --user-data-dir=/Users/me/Application Support/x --last"; p.Args != want || p.PPID != os.Getpid() || p.Name != name[:16] {
		t.Errorf("found as %+v, want %q of %d", p, want, os.Getpid())
	}
	child.Process.Kill()
	for end := time.Now().Add(10 * time.Second); find() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still there after it ended")
		}
	}
}
