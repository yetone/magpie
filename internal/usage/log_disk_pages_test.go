package usage

import (
	"bufio"
	"bytes"
	"os"
	"reflect"
	"testing"
	"time"
)

// heapMapped has log-v1.bin "mapped" from bytes a test can change, as a
// Windows changed the pages of a file replaced under its mapping (#11709).
func heapMapped(t *testing.T) {
	t.Helper()
	mapped, read := mapLogFile, logFileRead
	t.Cleanup(func() { mapLogFile, logFileRead = mapped, read })
	mapLogFile = func(path string) (*diskMapping, bool) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, false
		}
		return &diskMapping{data: b}, true
	}
	logFileRead = func(*diskMapping) {}
}

// saveDue has the next read save the file, as logDiskEvery later.
func saveDue() {
	logDiskWrote.Lock()
	logDiskWrote.at = time.Time{}
	logDiskWrote.Unlock()
}

// A block whose pages changed under the mapping is never saved: the file
// held it from then on, sound by its own sums, and every start read months
// of calls as none. The log is read again, and what is saved has them all.
func TestChangedPagesAreNotSaved(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	heapMapped(t)
	t.Cleanup(restartLog)
	restartLog()
	logLines(t, 0, 2*logBlockRows+300)
	readLogSnapshot()
	restartLog()
	s := readLogSnapshot()
	if len(s.blocks) < 2 || s.blocks[0].mapped == nil {
		t.Fatalf("%d blocks, want the file's", len(s.blocks))
	}
	clear(s.blocks[0].Archive)
	logLines(t, 2*logBlockRows+300, 2*logBlockRows)
	saveDue()
	got := logRead(t, readLogSnapshot())

	loaded := 0
	logDiskLoaded = func(n int) { loaded = n }
	t.Cleanup(func() { logDiskLoaded = nil })
	restartLog()
	kept := logRead(t, readLogSnapshot())
	if loaded == 0 {
		t.Error("nothing saved after the log was read again")
	}
	if err := os.Remove(logDiskPath()); err != nil {
		t.Fatal(err)
	}
	restartLog()
	want := logRead(t, readLogSnapshot())
	if n := len(want["rows"].([]string)); n < 4*logBlockRows*8/10 {
		t.Fatalf("%d rows of the log itself", n)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read on with %d rows, want the log's %d", len(got["rows"].([]string)), len(want["rows"].([]string)))
	}
	if !reflect.DeepEqual(kept, want) {
		t.Errorf("a start reads %d rows from the file, want the log's %d", len(kept["rows"].([]string)), len(want["rows"].([]string)))
	}
}

// A file saved with a block of zeros is not read, though its sums are
// right: the log is.
func TestEmptiedBlockIsNotRead(t *testing.T) {
	pageHome(t)
	settleLogClock(t)
	heapMapped(t)
	t.Cleanup(restartLog)
	restartLog()
	logLines(t, 0, 2*logBlockRows+300)
	want := logRead(t, readLogSnapshot())

	b, err := os.ReadFile(logDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := bufio.NewWriter(&out)
	emptied := 0
	for i := 0; len(b) > 0; i++ {
		raw, rest, ok := cutDiskEntry(b)
		if !ok {
			t.Fatal("not the file's entries")
		}
		if i > 0 && raw[0] != '[' && !bytes.Equal(raw, []byte("null")) { // not the header, nor the probes
			if _, _, archive, ok := diskEntryArchive(raw); ok && len(archive) > 0 {
				clear(archive)
				emptied++
			}
		}
		if err := writeDiskEntry(w, raw); err != nil {
			t.Fatal(err)
		}
		b = rest
	}
	w.Flush()
	if emptied < 2 {
		t.Fatalf("%d blocks emptied, want the 2 full ones", emptied)
	}
	if err := os.WriteFile(logDiskPath(), out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	restartLog()
	if got := logRead(t, readLogSnapshot()); !reflect.DeepEqual(got, want) {
		t.Fatalf("%d rows, want the log's %d", len(got["rows"].([]string)), len(want["rows"].([]string)))
	}
}
