package dirent

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// byHand has root watched with no system behind it: the test is the one
// that tells what changed, with say and heard.
func byHand(t *testing.T, root string) {
	t.Helper()
	probes := t.TempDir()
	fi, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	pfi, err := os.Stat(probes)
	if err != nil {
		t.Fatal(err)
	}
	starting.Lock()
	watched.Lock()
	roots, active, tried, was := watched.roots, watched.active, watched.tried, watched.probe
	vouched, gaveUp, late, synced := watched.vouched, watched.gaveUp, watched.late, watched.synced
	watched.roots = []watchRoot{{root, root, devOf(fi), fi}}
	watched.active, watched.tried = true, map[string]bool{root: true}
	watched.probe = probe{dir: probes, real: probes, dev: devOf(pfi)}
	watched.vouched, watched.gaveUp, watched.late, watched.synced = 0, 0, false, time.Time{}
	watched.Unlock()
	starting.Unlock()
	t.Cleanup(func() {
		Forget()
		starting.Lock()
		defer starting.Unlock()
		watched.Lock()
		defer watched.Unlock()
		watched.seq++
		watched.all = watched.seq
		watched.roots, watched.active, watched.tried, watched.probe = roots, active, tried, was
		watched.vouched, watched.gaveUp, watched.late, watched.synced = vouched, gaveUp, late, synced
	})
}

// waits has Watch wait d for its write to be heard.
func waits(t *testing.T, d time.Duration) {
	t.Helper()
	set := func(d time.Duration) time.Duration {
		watched.Lock()
		defer watched.Unlock()
		was := probeWait
		probeWait = d
		return was
	}
	was := set(d)
	t.Cleanup(func() {
		set(was)
		watched.Lock()
		defer watched.Unlock()
		watched.late = false // the next test's Watch waits again
	})
}

func probes() int { return Mark() }

// say is the system's word of the probe's write n, and of a change in
// each of dirs before it.
func say(n int, dirs ...string) {
	watched.Lock()
	of := filepath.Join(watched.probe.real, strconv.Itoa(n))
	watched.Unlock()
	heard(append(dirs, of), false)
}

// watchedBy is WatchSince of dir from mark, with nothing said to it: it
// has to come back by itself.
func watchedBy(t *testing.T, dir string, mark int) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); WatchSince(dir, mark) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		say(probes())
		<-done
		t.Fatal("Watch waits for a word that doesn't come")
	}
}

// saidTo is WatchSince of dir from mark, its write heard at once.
func saidTo(dir string, mark int) {
	before := probes()
	done := make(chan struct{})
	go func() { defer close(done); WatchSince(dir, mark) }()
	for {
		select {
		case <-done:
			return
		case <-time.After(time.Millisecond):
			if n := probes(); n > before {
				say(n)
			}
		}
	}
}

// handFolder is a folder by hand holding one file a day old, listed, and
// kept: the next Stats of it reads nothing.
func handFolder(t *testing.T) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	file = filepath.Join(dir, "a.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	day := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(file, day, day); err != nil {
		t.Fatal(err)
	}
	if _, ok := Stats(dir); !ok {
		t.Skip("no listing in bulk here, and no watch")
	}
	byHand(t, dir)
	waits(t, time.Hour)
	saidTo(dir, Mark())
	listedAs(t, dir)
	if _, read := listedAs(t, dir); read {
		t.Fatal("a watched folder nothing changed in was read again")
	}
	return dir, file
}

// listedAs is the size of dir's file by Stats, and whether the folder was
// read for it.
func listedAs(t *testing.T, dir string) (size int64, read bool) {
	t.Helper()
	before := reads.Load()
	l, ok := Stats(dir)
	if !ok {
		t.Fatalf("Stats(%s) failed", dir)
	}
	defer l.Done(dir)
	s, ok := l.Get("a.jsonl")
	if !ok {
		t.Fatalf("Stats(%s) has no a.jsonl", dir)
	}
	return s.Size, reads.Load() != before
}

// grow adds a line to file, whose folder nothing is said of, and has it a day
// old still, so only the folder's listing can show it.
func grow(t *testing.T, file string) int64 {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{\"type\":\"event\"}\n")
	f.Close()
	day := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(file, day, day); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

// A Requests page waited a second for macOS' word at Codex's folder and a
// second more at Claude Code's, on each poll of a busy Mac (#11900): one
// mark gives up once, and the next Watch writes and doesn't wait.
func TestWatchGivesUpOnceAMark(t *testing.T) {
	a := t.TempDir()
	b := filepath.Join(a, "projects")
	if err := os.Mkdir(b, 0o755); err != nil {
		t.Fatal(err)
	}
	byHand(t, a)
	watched.Lock()
	watched.tried[b] = true
	watched.Unlock()
	waits(t, time.Millisecond)

	before := probes()
	mark := Mark()
	watchedBy(t, a, mark)
	watchedBy(t, b, mark)
	watchedBy(t, a, mark)
	if n := probes() - before; n != 1 {
		t.Fatalf("%d writes waited for from one mark, want 1", n)
	}

	waits(t, time.Hour)
	watchedBy(t, a, Mark())
	if n := probes() - before; n != 2 {
		t.Fatalf("%d writes after a second mark, want 2: a word can end the waits only if one is written", n)
	}
}

// With no word of its write, a Watch vouches for nothing: a file written
// to since is seen by the next read, whose folder is listed.
func TestGivenUpFolderIsListed(t *testing.T) {
	dir, file := handFolder(t)
	want := grow(t, file)
	waits(t, time.Millisecond)
	for i := range 3 {
		watchedBy(t, dir, Mark())
		size, read := listedAs(t, dir)
		if size != want || !read {
			t.Fatalf("read %d after a wait given up: %d bytes, read %v; the file has %d", i, size, read, want)
		}
		want = grow(t, file)
	}
}

// A word that comes after its wait gave up still vouches for every
// change before its write: what was listed is taken as it is, and a
// folder said to have changed is listed.
func TestLateWordVouches(t *testing.T) {
	dir, file := handFolder(t)
	waits(t, time.Millisecond)
	watchedBy(t, dir, Mark())
	if _, read := listedAs(t, dir); !read {
		t.Fatal("a folder was taken as it was with no word of the write")
	}
	say(probes())
	if _, read := listedAs(t, dir); read {
		t.Fatal("an unchanged folder was read again after the late word")
	}

	want := grow(t, file)
	watchedBy(t, dir, Mark())
	say(probes(), dir)
	if size, read := listedAs(t, dir); size != want || !read {
		t.Fatalf("after the late word of a change: %d bytes, read %v; the file has %d", size, read, want)
	}
}

// The late word of an earlier write says nothing of a change made after
// it, before a later write whose word hasn't come.
func TestLateWordOfAnEarlierWrite(t *testing.T) {
	dir, file := handFolder(t)
	waits(t, time.Millisecond)
	watchedBy(t, dir, Mark())
	first := probes()
	want := grow(t, file)
	watchedBy(t, dir, Mark())
	say(first)
	if size, read := listedAs(t, dir); size != want || !read {
		t.Fatalf("after an earlier write's word: %d bytes, read %v; the file has %d", size, read, want)
	}
	say(probes(), dir)
	listedAs(t, dir)
	if _, read := listedAs(t, dir); read {
		t.Fatal("an unchanged folder was read again after the last word")
	}
}

// An earlier write's word doesn't end the wait for a later one, and the
// later one's makes the earlier's needless.
func TestWordEndsItsOwnWait(t *testing.T) {
	a := t.TempDir()
	byHand(t, a)
	waits(t, time.Millisecond)
	watchedBy(t, a, Mark())
	first := probes()
	watched.Lock()
	watched.late = false
	watched.Unlock()
	waits(t, time.Hour)
	done := make(chan struct{})
	go func() { defer close(done); Watch(a) }()
	for probes() == first {
		time.Sleep(time.Millisecond)
	}
	say(first)
	watched.Lock()
	waiting := len(watched.probe.sent)
	watched.Unlock()
	if waiting != 1 {
		t.Fatalf("%d writes waited for after the earlier one's word, want the later one", waiting)
	}
	say(first + 1)
	<-done
	watched.Lock()
	defer watched.Unlock()
	if watched.vouched != first+1 || watched.gaveUp != first || watched.late || len(watched.probe.sent) != 0 {
		t.Fatalf("after its word: vouched %d, gave up %d, late %v, %d writes left", watched.vouched, watched.gaveUp, watched.late, len(watched.probe.sent))
	}
}

// The waits begin again with the first word that comes in time.
func TestWordInTimeEndsLate(t *testing.T) {
	a := t.TempDir()
	byHand(t, a)
	waits(t, time.Millisecond)
	watchedBy(t, a, Mark())
	time.Sleep(5 * time.Millisecond)
	say(probes())
	late := func() bool { watched.Lock(); defer watched.Unlock(); return watched.late }
	if !late() {
		t.Fatal("a word that came after the wait ended was taken as in time")
	}
	waits(t, time.Hour)
	watchedBy(t, a, Mark())
	say(probes())
	if late() {
		t.Fatal("a word came in time, and Watch still doesn't wait")
	}
}

// Words that never come are not kept for ever.
func TestUnheardWritesAreBounded(t *testing.T) {
	a := t.TempDir()
	byHand(t, a)
	waits(t, time.Nanosecond)
	for range sentKept * 3 {
		Watch(a)
	}
	watched.Lock()
	defer watched.Unlock()
	if n := len(watched.probe.sent); n != sentKept {
		t.Fatalf("%d writes kept, want %d", n, sentKept)
	}
	if last := watched.probe.sent[sentKept-1].n; last != watched.probe.n {
		t.Fatalf("the newest kept is %d of %d", last, watched.probe.n)
	}
}
