package sessions

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// A save right after another waits out saveGap rather than writing the
// whole index again (each Sessions poll wrote it), and Saved writes it at
// once, not after the gap.
func TestSaveWaitsOutTheGap(t *testing.T) {
	setup(t)
	var writes atomic.Int32
	old := saveGap
	saveGap = time.Hour
	saveHook = func() { writes.Add(1) }
	t.Cleanup(func() { saveGap, saveHook = old, nil })
	saved()
	saving.Lock()
	saving.wrote = time.Time{}
	saving.Unlock()

	saveCache()
	saved()
	if n := writes.Load(); n != 1 {
		t.Fatalf("%d writes of the first save, want 1", n)
	}
	saveCache()
	saveCache()
	time.Sleep(50 * time.Millisecond) // room for a write the gap should hold back
	if n := writes.Load(); n != 1 {
		t.Fatalf("%d writes with saveGap not yet past, want the first only", n)
	}
	done := make(chan struct{})
	go func() { saved(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Saved waited out the gap")
	}
	if n := writes.Load(); n != 2 {
		t.Fatalf("%d writes once Saved, want the two saves in a row folded into one", n)
	}
}

// A scan's last save is written at once, not saveGap after the save before
// it: a magpie quit or updated within that minute kept none of the scan,
// and each start read 22 GB of rollouts again. A poll's few files still
// wait out the gap.
func TestScanSavedWithoutTheGap(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	var writes atomic.Int32
	old, oldScan := saveGap, scanFiles
	saveGap, scanFiles = time.Hour, 8
	saveHook = func() { writes.Add(1) }
	t.Cleanup(func() { saved(); saveGap, scanFiles, saveHook = old, oldScan, nil })
	statsAt(0, statsNow)
	saved()
	gapFromNow := func() {
		saving.Lock()
		saving.wrote = time.Now()
		saving.Unlock()
		writes.Store(0)
	}

	gapFromNow()
	moreSessions(t, claude, 12)
	statsAt(0, statsNow)
	for end := time.Now().Add(10 * time.Second); writes.Load() == 0; {
		if time.Now().After(end) {
			t.Fatal("a scan's last save waited out saveGap")
		}
		time.Sleep(10 * time.Millisecond)
	}

	saved()
	gapFromNow()
	p := filepath.Join(claude, "projects", "-work-many", "33333333-2222-3333-4444-000000000000.jsonl")
	if err := os.WriteFile(p, []byte(ccMsg("m0", "2026-09-21T10:00:00.000Z", 200, 20)), 0o644); err != nil {
		t.Fatal(err)
	}
	statsAt(0, statsNow)
	time.Sleep(100 * time.Millisecond) // room for a write the gap should hold back
	if n := writes.Load(); n != 0 {
		t.Fatalf("a poll's save written %d times inside saveGap", n)
	}
}

// pollGaps sets the gaps a save waits for one test, and counts the saves
// written. The save before is written now.
func pollGaps(t *testing.T, gap, poll time.Duration, read int64) (writes *atomic.Int32, wroteNow func()) {
	t.Helper()
	writes = new(atomic.Int32)
	oldGap, oldPoll, oldRead := saveGap, pollSaveGap, pollSaveRead
	saveGap, pollSaveGap, pollSaveRead = gap, poll, read
	saveHook = func() { writes.Add(1) }
	t.Cleanup(func() {
		saved()
		saveGap, pollSaveGap, pollSaveRead, saveHook = oldGap, oldPoll, oldRead, nil
	})
	return writes, func() {
		saved()
		saving.Lock()
		saving.wrote = time.Now()
		saving.Unlock()
		writes.Store(0)
	}
}

// written waits for a save to be written.
func written(t *testing.T, writes *atomic.Int32, why string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); writes.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(why)
		}
	}
}

// growSession adds a message to a session file of moreSessions'.
func growSession(t *testing.T, claude, id string) {
	t.Helper()
	p := filepath.Join(claude, "projects", "-work-many", "33333333-2222-3333-4444-000000000000.jsonl")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(ccMsg(id, "2026-09-21T10:00:00.000Z", 200, 20)); err != nil {
		t.Fatal(err)
	}
}

// An open Usage page's polls read the few lines live sessions gained; their
// saves wait pollSaveGap, not saveGap: at saveGap each minute of an agent's
// work wrote the whole index again. Once they have read pollSaveRead since
// the last save, theirs waits saveGap alone, and that is counted again from
// the save written.
func TestPollSaveWaitsLonger(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	moreSessions(t, claude, 1)
	writes, wroteNow := pollGaps(t, time.Millisecond, time.Hour, 1<<20)
	statsAt(0, statsNow)

	wroteNow()
	growSession(t, claude, "a1")
	statsAt(0, statsNow)
	time.Sleep(100 * time.Millisecond) // room for a write saveGap would let go
	if n := writes.Load(); n != 0 {
		t.Fatalf("a poll's save written %d times inside pollSaveGap", n)
	}
	saving.Lock()
	read := saving.read
	saving.Unlock()
	if read <= 0 {
		t.Fatalf("%d bytes counted for a poll that read a line", read)
	}

	pollSaveRead = read + 1
	growSession(t, claude, "a2")
	statsAt(0, statsNow)
	written(t, writes, "the polls read pollSaveRead, and their save still waits pollSaveGap")

	// one line read since that save, fewer bytes than pollSaveRead
	wroteNow()
	growSession(t, claude, "a3")
	statsAt(0, statsNow)
	time.Sleep(100 * time.Millisecond)
	if n := writes.Load(); n != 0 {
		t.Fatalf("%d writes: what was read before the save written still counts", n)
	}
}

// A change the user made (a session deleted, moved) waits no longer than
// saveGap, also while a poll's save waits out pollSaveGap.
func TestChangeSavedWhilePollWaits(t *testing.T) {
	setup(t)
	writes, wroteNow := pollGaps(t, time.Millisecond, time.Hour, 1<<20)
	wroteNow()
	saveCacheWithin(pollGap(1))
	time.Sleep(50 * time.Millisecond) // the writer is asleep by now, or the change finds it awake
	if n := writes.Load(); n != 0 {
		t.Fatalf("a poll's save written %d times inside pollSaveGap", n)
	}
	saveCache()
	written(t, writes, "a change's save waited out the poll's gap")
}

// A writer that wrote sleeps out the gap it was asked with nothing to
// write. A poll's save asked meanwhile waits its own gap, not what was left
// of that one.
func TestPollSaveAskedWhileWriterSleeps(t *testing.T) {
	setup(t)
	writes, wroteNow := pollGaps(t, 200*time.Millisecond, time.Hour, 1<<20)
	wroteNow()
	saveCache()
	written(t, writes, "a change's save was not written")
	writes.Store(0)
	saveCacheWithin(pollGap(1))
	time.Sleep(500 * time.Millisecond) // past the 200 ms the writer sleeps
	if n := writes.Load(); n != 0 {
		t.Fatalf("a poll's save written %d times once the gap before it ended", n)
	}
}
