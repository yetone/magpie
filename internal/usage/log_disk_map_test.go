package usage

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// letGo removes path, and what a save set aside of it, once nothing maps
// them: Windows refuses to remove a file that is mapped, and TempDir's
// cleanup would fail the test on it. Called after t.TempDir, so that it
// runs before that cleanup.
func letGo(t *testing.T, path string) {
	t.Helper()
	t.Cleanup(func() {
		var left []string
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			runtime.GC() // a mapping goes with what holds it
			os.Remove(path)
			aside, _ := filepath.Glob(path + ".old-*")
			for _, p := range aside {
				os.Remove(p)
			}
			if left, _ = filepath.Glob(path + "*"); len(left) == 0 {
				return
			}
		}
		t.Errorf("still mapped after the test: %v", left)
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

// The blocks a parse of the whole log made are of the pages of the file it
// wrote, from that read on: they stayed in the heap until the next start,
// and a start under new code parses the whole log (#11607). A later save
// moves them all to its file, so the one before it is let go.
func TestLogDiskSavedBlocksMapped(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	letGo(t, logDiskPath())
	t.Cleanup(restartLog)
	most := logHeapMost
	t.Cleanup(func() { logHeapMost = most })
	logHeapMost = 1
	if m, ok := mapLogFile(os.Args[0]); !ok || m == nil {
		t.Skip("no file is mapped here")
	}
	restartLog()
	logLines(t, 0, 2*logBlockRows+300)
	s := readLogSnapshot()
	one := func(s *logSnapshot) *diskMapping {
		t.Helper()
		n := s.full.n
		if n < 2 || len(s.blocks) != n+1 {
			t.Fatalf("%d full of %d blocks, want the last alone not full", n, len(s.blocks))
		}
		m := s.blocks[0].mapped
		for i, c := range append(s.probes[:s.full.probes:s.full.probes], s.blocks[:n]...) {
			if c.mapped == nil || c.mapped != m {
				t.Fatalf("block %d: not of the file just written", i)
			}
			if c.serial == 0 {
				t.Fatalf("block %d: lost its serial", i)
			}
		}
		if s.blocks[n].mapped != nil {
			t.Fatal("the last block, not full, is of the file")
		}
		return m
	}
	first := one(s)
	got := logRead(t, s)
	serial, held := s.blocks[0].serial, s.blocks[0]

	save := func() {
		logDiskWrote.Lock()
		logDiskWrote.at = time.Time{} // logDiskEvery has passed
		logDiskWrote.Unlock()
	}
	// too little to give back: the blocks stay the ones they were
	logHeapMost = 1 << 30
	logLines(t, 2*logBlockRows+300, logBlockRows)
	save()
	if s = readLogSnapshot(); s.blocks[0] != held || logHeapBytes(s) == 0 {
		t.Fatal("moved with less than logHeapMost in the heap")
	}
	logHeapMost = 1
	logLines(t, 3*logBlockRows+300, logBlockRows)
	save()
	s = readLogSnapshot()
	if one(s) == first {
		t.Fatal("still of the file before the save")
	}
	if s.blocks[0].serial != serial {
		t.Fatal("a block moved to the file is another by its serial")
	}
	now := logRead(t, s)

	// and what they read as is what a parse of the whole log does
	restartLog()
	if err := os.Remove(logDiskPath()); err != nil {
		t.Fatal(err)
	}
	mapped := mapLogFile
	mapLogFile = func(string) (*diskMapping, bool) { return nil, false }
	t.Cleanup(func() { mapLogFile = mapped })
	s = readLogSnapshot()
	if s.blocks[0].mapped != nil {
		t.Fatal("mapped with nothing to map")
	}
	if want := logRead(t, s); !reflect.DeepEqual(now, want) {
		t.Fatal("the blocks of the file read otherwise than the parsed ones")
	}
	if a, b := len(got["rows"].([]string)), len(now["rows"].([]string)); a == 0 || b <= a {
		t.Fatalf("%d rows, then %d", a, b)
	}
}
