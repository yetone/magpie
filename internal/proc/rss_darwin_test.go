package proc

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The kernel's figure is the one ps prints: a child's, held still, read
// both ways agrees within the little it can move between the two reads.
// The child is read once it runs sleep: just after Start it can still be
// the forked copy that hasn't exec'd yet (112 KiB on macOS CI, where ps a
// moment later saw sleep's 1248 KiB), and while dyld loads sleep's
// libraries its memory still grows. So the two are read until they agree,
// as a settled child's do; a figure in the wrong unit never does.
func TestResidentsAgreeWithPS(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	child := cmd.Process.Pid
	var got, want int64
	for deadline := time.Now().Add(10 * time.Second); ; {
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
		out, err := exec.Command("ps", "-o", "comm=,rss=", "-p", strconv.Itoa(child)).Output()
		if err != nil {
			t.Fatal(err)
		}
		f := strings.Fields(string(out))
		if len(f) != 2 {
			t.Fatalf("ps printed %q", out)
		}
		kib, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		got, want = rows[i].bytes, kib<<10
		if strings.HasSuffix(f[0], "sleep") && got >= want/2 && got <= want*2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the kernel says %d bytes, ps %d KiB (%s)", got, kib, f[0])
		}
		time.Sleep(20 * time.Millisecond)
	}
}
