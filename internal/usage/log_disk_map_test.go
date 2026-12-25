package usage

import (
	"bytes"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// letGo removes path once nothing maps it: Windows refuses to remove a
// file that is mapped, and TempDir's cleanup would fail the test on it.
// Called after t.TempDir, so that it runs before that cleanup.
func letGo(t *testing.T, path string) {
	t.Helper()
	t.Cleanup(func() {
		var err error
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			runtime.GC() // a mapping goes with what holds it
			if err = os.Remove(path); err == nil || os.IsNotExist(err) {
				return
			}
		}
		t.Errorf("still mapped after the test: %v", err)
	})
}

// The log's full blocks a start reads from log-v1.bin are of the file's
// pages too, not of the heap (#2278).
func TestLogDiskBlocksMapped(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	letGo(t, logDiskPath())
	t.Cleanup(restartLog)
	restartLog()
	logLines(t, 0, 2*logBlockRows+300)
	readLogSnapshot()
	if _, err := os.Stat(logDiskPath()); err != nil {
		t.Fatalf("the full blocks weren't kept: %v", err)
	}
	restartLog()
	s := readLogSnapshot()
	if len(s.blocks) < 2 {
		t.Fatalf("%d blocks", len(s.blocks))
	}
	for i, c := range s.blocks[:2] {
		if c.mapped == nil {
			t.Fatalf("block %d: read from the file into the heap", i)
		}
		at, start := uintptr(unsafe.Pointer(unsafe.SliceData(c.Archive))), uintptr(unsafe.Pointer(unsafe.SliceData(c.mapped.data)))
		if at < start || at+uintptr(len(c.Archive)) > start+uintptr(len(c.mapped.data)) {
			t.Fatalf("block %d: archive outside the mapping", i)
		}
	}
	// A save while they are mapped replaces the file, and leaves what they
	// hold: Windows was thought to refuse it, and read the file into the
	// heap instead (unscientific-9 on Discord).
	held, before := s.blocks[0], bytes.Clone(s.blocks[0].Archive)
	was, err := os.Stat(logDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	logLines(t, 2*logBlockRows+300, 2*logBlockRows)
	logDiskWrote.Lock()
	logDiskWrote.at = time.Time{} // logDiskEvery has passed
	logDiskWrote.Unlock()
	readLogSnapshot()
	if now, err := os.Stat(logDiskPath()); err != nil || now.Size() <= was.Size() {
		t.Fatalf("not saved over the mapped file: %v", err)
	}
	if !bytes.Equal(held.Archive, before) {
		t.Fatal("a mapped block changed under a save")
	}
	restartLog()
	if s := readLogSnapshot(); len(s.blocks) < 4 || s.blocks[3].mapped == nil {
		t.Fatalf("%d blocks after the save, want 4 of the file written", len(s.blocks))
	}
}
