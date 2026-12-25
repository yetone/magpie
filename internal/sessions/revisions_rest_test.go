package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// restRevisions has windows wait d for this test.
func restRevisions(t *testing.T, d time.Duration) {
	t.Helper()
	was := revRest
	revRest = d
	t.Cleanup(func() {
		writeResting(time.Time{})
		revRest = was
	})
}

func restingNow() (files, weight int) {
	restingRevisions.Lock()
	defer restingRevisions.Unlock()
	return len(restingRevisions.byPath), restingRevisions.weight
}

func onDisk(path string) bool { _, err := os.Stat(path); return err == nil }

// restSession is a Claude session of n messages: grow adds one, read reads
// its calls.
func restSession(t *testing.T, n int) (path string, grow func(), read func() []Call) {
	t.Helper()
	d := setupCalls(t)
	path = filepath.Join(d.claude, "projects", "fixture", "session.jsonl")
	at := time.Now().Add(-time.Hour)
	line := func(i int) string {
		id := fmt.Sprint(i)
		return string(claudeUsageLine(at.Add(time.Duration(i)*time.Second), id, "req-"+id, "m", Tokens{Input: 1, Output: 2}, "", true))
	}
	lines := make([]string, n)
	for i := range lines {
		lines[i] = line(i)
	}
	writeLines(t, path, lines...)
	return path, func() {
			appendText(t, path, line(n)+"\n")
			n++
		}, func() []Call {
			t.Helper()
			for _, source := range CallSources() {
				if source.Path == path {
					return ReadCallSource(source)
				}
			}
			t.Fatal("source missing")
			return nil
		}
}

// A session still growing has its window written once it rests, not at each
// read, and is read on meanwhile, in this process and after a restart.
func TestRevisionsRestWhileSessionGrows(t *testing.T) {
	restRevisions(t, time.Hour)
	path, grow, read := restSession(t, 300)
	read()
	shard, err := os.Stat(callCachePath(path))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		grow()
		// memory lets a window go when more sessions are at work than it
		// keeps windows for (trimCallRevisions)
		callsMu.Lock()
		callCache, callOrder = map[string]*callFile{}, nil
		callContinuations, callContinuationOrder = map[string]callContinuation{}, nil
		callsMu.Unlock()
		read()
	}
	if onDisk(callRevisionsPath(path)) {
		t.Fatal("the window of a session still growing was written")
	}
	if files, _ := restingNow(); files != 1 {
		t.Fatalf("%d windows wait, want 1", files)
	}
	Saved()
	if files, weight := restingNow(); files != 0 || weight != 0 {
		t.Fatalf("%d windows of %d entries wait after Saved", files, weight)
	}
	if !onDisk(callRevisionsPath(path)) {
		t.Fatal("Saved left the window unwritten")
	}
	Reset()
	grow()
	got := read()
	if now, err := os.Stat(callCachePath(path)); err != nil || !os.SameFile(shard, now) {
		t.Fatalf("the grown file was read again from its start (%v)", err)
	}
	Reset()
	os.Remove(callCachePath(path))
	os.Remove(callRevisionsPath(path))
	if want := read(); len(got) != 304 || !reflect.DeepEqual(got, want) {
		t.Fatalf("read on: %d calls, from the start: %d", len(got), len(want))
	}
}

// Each read puts the write off; the timer writes it once none came.
func TestRevisionsWrittenOnceAtRest(t *testing.T) {
	restRevisions(t, time.Hour)
	path, grow, read := restSession(t, 20)
	due := func() time.Time {
		restingRevisions.Lock()
		defer restingRevisions.Unlock()
		return restingRevisions.byPath[path].due
	}
	read()
	first := due()
	time.Sleep(2 * time.Millisecond)
	grow()
	read()
	if second := due(); !second.After(first) {
		t.Fatalf("due %v, then %v: a new line didn't put the write off", first, second)
	}
	writeResting(first)
	if onDisk(callRevisionsPath(path)) {
		t.Fatal("written when the first read's window was due")
	}
	restingRevisions.Lock()
	armed := restingRevisions.timer != nil
	restingRevisions.Unlock()
	if !armed {
		t.Fatal("no timer for the window still waiting")
	}
	writeResting(due())
	if !onDisk(callRevisionsPath(path)) {
		t.Fatal("not written when due")
	}

	// by the timer itself
	os.Remove(callRevisionsPath(path))
	revRest = time.Millisecond
	grow()
	read()
	for end := time.Now().Add(time.Minute); !onDisk(callRevisionsPath(path)); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the timer wrote nothing")
		}
	}
}

// What waits is bounded: past it a window is written at once, and those
// waiting stay.
func TestRevisionsRestBounded(t *testing.T) {
	restRevisions(t, time.Hour)
	d := setupCalls(t)
	if err := os.MkdirAll(callCacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	window := func(name string, n int) *callFile {
		entries := make([]claudeWindowEntry, n)
		for i := range entries {
			entries[i] = claudeWindowEntry{Key: fmt.Sprint(name, i), M: &claudeContribution{Request: "r"}}
		}
		return &callFile{Agent: "claude", Path: filepath.Join(d.claude, name), Off: 1, Mod: time.Now().UnixNano(), Claude: claudeWindowOf(entries)}
	}
	waits := func(st *callFile) bool { return restingFor(st) != nil }
	var all []*callFile
	for i := range restingFiles + 1 {
		st := window(fmt.Sprint("s", i, "-"), 1)
		restCallRevisions(st)
		all = append(all, st)
	}
	last := all[restingFiles]
	if files, _ := restingNow(); files != restingFiles || !waits(all[0]) || waits(last) || !onDisk(callRevisionsPath(last.Path)) {
		t.Fatalf("%d windows wait, the first %v, the last %v and on disk %v", files, waits(all[0]), waits(last), onDisk(callRevisionsPath(last.Path)))
	}
	restCallRevisions(all[0]) // one that waits already takes no new place
	if !waits(all[0]) || onDisk(callRevisionsPath(all[0].Path)) {
		t.Fatal("a window waiting was written when its session was read again")
	}
	writeResting(time.Time{})
	if files, weight := restingNow(); files != 0 || weight != 0 {
		t.Fatalf("%d windows of %d entries left", files, weight)
	}

	big := window("big-", 1)
	per := big.revisionWeight()
	for i := 0; ; i++ {
		st := window(fmt.Sprint("w", i, "-"), restingEntries/4/per)
		restCallRevisions(st)
		if !waits(st) {
			if !onDisk(callRevisionsPath(st.Path)) {
				t.Fatal("neither waiting nor on disk")
			}
			break
		}
		if i == restingFiles {
			t.Fatal("no bound on the entries waiting")
		}
	}
	if _, weight := restingNow(); weight == 0 || weight > restingEntries {
		t.Fatalf("%d entries wait, want at most %d", weight, restingEntries)
	}
}

// A window written late never lands on what came after it.
func TestRevisionsLateWrite(t *testing.T) {
	restRevisions(t, time.Hour)
	path, grow, read := restSession(t, 20)
	waiting := func() restingRevision {
		restingRevisions.Lock()
		defer restingRevisions.Unlock()
		return restingRevisions.byPath[path]
	}
	read()
	first := waiting()
	if first.st == nil {
		t.Fatal("the window read isn't waiting")
	}
	grow()
	read()
	first.write()
	if onDisk(callRevisionsPath(path)) {
		t.Fatal("the window of an older read was written")
	}
	if waiting().st == nil {
		t.Fatal("writing the older one dropped the newer")
	}
	second := waiting()
	other := *second.st
	if other.Off++; restingFor(second.st) == nil || restingFor(&other) != nil {
		t.Fatal("the window waiting isn't found for its own read's shard, or is for another's")
	}
	removeCallRevisions(path)
	second.write()
	if files, weight := restingNow(); onDisk(callRevisionsPath(path)) || files != 0 || weight != 0 {
		t.Fatalf("a window taken away was written, or waits (%d, %d entries)", files, weight)
	}

	// one written at once takes the place of the one waiting
	grow()
	read()
	st := waiting().st
	writeCallRevisions(st)
	if files, weight := restingNow(); files != 0 || weight != 0 || !onDisk(callRevisionsPath(path)) {
		t.Fatalf("%d windows of %d entries wait after one was written at once", files, weight)
	}
}
