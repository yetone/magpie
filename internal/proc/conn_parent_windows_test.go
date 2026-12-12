package proc

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The parent a process tells of itself is the one the snapshot of every
// process has, for every process that can be asked: parent stopped
// taking a snapshot a call, and an answer it gives must be the one the
// snapshot gave.
func TestParentAsTheSnapshotHasIt(t *testing.T) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snap)
	want := map[int]int{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		want[int(e.ProcessID)] = int(e.ParentProcessID)
	}
	asked := 0
	for pid, pp := range want {
		got, ok := parentOf(pid)
		if !ok {
			continue
		}
		asked++
		if got != pp {
			// gone and its id taken again since the snapshot
			if again, ok := parentOf(pid); !ok || again != got || parentInSnapshot(pid) != got {
				t.Errorf("pid %d: parent %d, the snapshot has %d", pid, got, pp)
			}
		}
	}
	if asked == 0 || want[os.Getpid()] == 0 {
		t.Fatalf("no process could be asked (%d in the snapshot)", len(want))
	}
	if got := Parent(os.Getpid()); got != want[os.Getpid()] {
		t.Fatalf("Parent of this test: %d, the snapshot has %d", got, want[os.Getpid()])
	}
	if got := Parent(1 << 30); got != 0 {
		t.Fatalf("a pid no process has: parent %d", got)
	}
}
