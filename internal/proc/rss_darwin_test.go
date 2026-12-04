package proc

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The kernel's figure is the one ps prints: a child's, held still, read
// both ways agrees within the little it can move between the two reads.
func TestResidentsAgreeWithPS(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	child := cmd.Process.Pid
	rows, err := residents(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(rows, func(r resident) bool { return r.pid == child })
	if i < 0 {
		t.Fatalf("the child %d isn't under %d: %+v", child, os.Getpid(), rows)
	}
	if rows[i].ppid != os.Getpid() {
		t.Fatalf("%+v; its parent is %d", rows[i], os.Getpid())
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(child)).Output()
	if err != nil {
		t.Fatal(err)
	}
	kib, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	got, want := rows[i].bytes, kib<<10
	if got < want/2 || got > want*2 {
		t.Fatalf("the kernel says %d bytes, ps %d KiB", got, kib)
	}
}
