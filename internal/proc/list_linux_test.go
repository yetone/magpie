package proc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// A container's image often has no ps and no pgrep: magpie's own, on
// debian-slim, logged "exec: \"ps\": executable file not found in $PATH"
// at every look at the Codex app's processes (hanzai on Discord).
func TestListsProcessesWithoutPs(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep here")
	}
	cmd := exec.Command(sleep, "61.25")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	t.Setenv("PATH", t.TempDir())
	want := sleep + " 61.25"
	// Start returns once the child has taken its new command line
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ps, err := List(ctx, "sleep")
	if err != nil {
		t.Fatalf("List without ps: %v", err)
	}
	if !slices.Contains(ps, Process{PID: cmd.Process.Pid, Args: want}) {
		t.Errorf("List without ps hasn't %d %q", cmd.Process.Pid, want)
	}
	ks, err := Family(ctx)
	if err != nil {
		t.Fatalf("Family without ps: %v", err)
	}
	if !slices.Contains(ks, Kin{PID: cmd.Process.Pid, PPID: os.Getpid(), Args: want}) {
		t.Errorf("Family without ps hasn't %d under %d %q", cmd.Process.Pid, os.Getpid(), want)
	}
	got, err := Matching(ctx, `(^|/)sleep 61\.25$`)
	if err != nil {
		t.Fatalf("Matching without pgrep: %v", err)
	}
	if !slices.Contains(got, Process{PID: cmd.Process.Pid, Args: want}) {
		t.Errorf("Matching without pgrep = %v, want %d %q", got, cmd.Process.Pid, want)
	}
	if got, err := Matching(ctx, `^no such command line$`); err != nil || len(got) != 0 {
		t.Errorf("Matching nothing = %v, %v", got, err)
	}
}

// /proc's odd rows: a name with spaces and parentheses, a process with no
// command line, one that ended between the listing and the read.
func TestProcKin(t *testing.T) {
	root := t.TempDir()
	put := func(pid, stat, cmdline string) {
		d := filepath.Join(root, pid)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if stat == "" {
			return
		}
		for name, v := range map[string]string{"stat": stat, "cmdline": cmdline} {
			if err := os.WriteFile(filepath.Join(d, name), []byte(v), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	put("1", "1 (magpie) S 0 1 1", "/magpie\x00serve\x00")
	put("7", "7 (a (b) c) S 1 7 7", "/opt/a (b) c\x00--x\x00a b\x00")
	put("9", "9 (kthreadd) S 2 0 0", "")
	put("11", "", "")
	put("self", "1 (magpie) S 0 1 1", "/magpie\x00")
	got, err := procKin(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b Kin) int { return a.PID - b.PID })
	want := []Kin{{1, 0, "/magpie serve"}, {7, 1, "/opt/a (b) c --x a b"}, {9, 2, "[kthreadd]"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("procKin = %#v, want %#v", got, want)
	}
	if got, err := procKin(t.TempDir()); err == nil {
		t.Fatalf("an empty /proc read as %v, want an error", got)
	}
}
