package proc

import (
	"os/exec"
	"regexp"
	"strconv"
	"testing"
)

// A process's footprint is footprint(1)'s, the figure Activity Monitor
// shows, not its resident size: a web content process read 45MB resident
// beside a footprint of 684MB.
func TestFootprintIsFootprints(t *testing.T) {
	if _, err := exec.LookPath("footprint"); err != nil {
		t.Skip("no footprint(1)")
	}
	child := startHolder(t, "64")
	pid := child.Process.Pid
	got, err := footprint(pid)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("footprint", "-f", "bytes", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Skipf("footprint(1) can't read %d: %v", pid, err)
	}
	m := regexp.MustCompile(`Footprint: (\d+) B`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("footprint(1) said %s", out)
	}
	want, _ := strconv.ParseInt(string(m[1]), 10, 64)
	// both read a process that holds still; a page or two may move
	if d := got - want; d < -4<<20 || d > 4<<20 {
		t.Fatalf("footprint read %d bytes, footprint(1) %d", got, want)
	}
	if got < 60<<20 {
		t.Fatalf("a process that touched 64 MiB has a footprint of %d", got)
	}
}
