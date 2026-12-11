package proc

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// startHolder starts this test binary holding mib MiB, and waits until it
// has touched them.
func startHolder(t *testing.T, mib string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "MAGPIE_PROC_HOLD="+mib)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(out).ReadString('\n')
		line <- s
	}()
	select {
	case s := <-line:
		if strings.TrimSpace(s) != "holding" {
			t.Fatalf("the holder said %q", s)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the holder never said it holds")
	}
	return cmd
}

// An app's memory lists itself and what it started, each by its own
// executable's name and holding what it holds: a child that touched 96
// MiB is read at no less, and far from a gigabyte.
func TestAppMemoryListsWhatItStarted(t *testing.T) {
	child := startHolder(t, "96")
	rows, err := AppMemory(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	self := slices.IndexFunc(rows, func(h Held) bool { return h.PID == os.Getpid() })
	kid := slices.IndexFunc(rows, func(h Held) bool { return h.PID == child.Process.Pid })
	if self < 0 || kid < 0 {
		t.Fatalf("%d or its child %d isn't in %+v", os.Getpid(), child.Process.Pid, rows)
	}
	exe := strings.ToLower(filepath.Base(os.Args[0]))
	if r := rows[self]; r.Bytes < 1<<20 || r.PPID != os.Getppid() {
		t.Errorf("this process: %+v; its parent is %d", r, os.Getppid())
	}
	r := rows[kid]
	if r.PPID != os.Getpid() || r.Bytes < 90<<20 || r.Bytes > 1<<30 {
		t.Errorf("the child holding 96 MiB: %+v (%d MiB)", r, r.Bytes>>20)
	}
	// macOS' process table cuts a name at 16 bytes; the path isn't cut
	if got := strings.ToLower(r.Name); got != exe {
		t.Errorf("the child is named %q, not %q", r.Name, exe)
	}
	if _, err := AppMemory(-7); err == nil {
		t.Error("a pid no process has was read")
	}
}
