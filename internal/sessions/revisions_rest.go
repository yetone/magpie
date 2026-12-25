package sessions

import (
	"os"
	"sync"
	"time"
)

// revRest is how long a read's window waits in memory for its session's next
// line before it is written beside the shard (writeCallRevisions). The window
// on disk is only read when it is of the shard's last read, so the one of a
// session still growing is out of date at its next line: with ten sessions
// at work and a Usage page open, each window was written whole every 5
// seconds, ~2.5 MB a minute for a restart that didn't come. Saved writes the
// ones waiting. After a crash such a session is read once from its first
// line. A var for the tests.
var revRest = time.Minute

// The windows waiting are bounded, in entries and in number: one past either
// bound is written at once, and the ones waiting stay, so that sessions read
// in turn don't push each other out at every read. Most are the ones
// callCache holds anyway.
const (
	restingFiles   = 32
	restingEntries = 4 * revisionEntries
)

type restingRevision struct {
	st     *callFile // the window and its read's place only
	file   string    // where it goes
	weight int
	due    time.Time
}

var restingRevisions struct {
	sync.Mutex
	byPath map[string]restingRevision
	weight int
	timer  *time.Timer
}

// revWrites is held for a write of a .rev file: one written late never lands
// on a newer one.
var revWrites sync.Mutex

// restCallRevisions keeps st's window for revRest, or writes it now when it
// may not wait.
func restCallRevisions(st *callFile) {
	if revRest <= 0 || st.Claude == nil && !codexCallsKept(st) {
		writeCallRevisions(st)
		return
	}
	r := &restingRevisions
	n := st.revisionWeight()
	r.Lock()
	was, waits := r.byPath[st.Path]
	if r.weight-was.weight+n > restingEntries || !waits && len(r.byPath) == restingFiles {
		r.Unlock()
		writeCallRevisions(st)
		return
	}
	defer r.Unlock()
	if r.byPath == nil {
		r.byPath = map[string]restingRevision{}
	}
	r.weight += n - was.weight
	r.byPath[st.Path] = restingRevision{
		st: &callFile{Agent: st.Agent, Path: st.Path, Mod: st.Mod, Off: st.Off, ContentHash: st.ContentHash,
			CompactMs: st.CompactMs, Claude: st.Claude, CX: st.CX},
		file: callRevisionsPath(st.Path), weight: n, due: time.Now().Add(revRest),
	}
	if r.timer == nil {
		r.timer = time.AfterFunc(revRest, writeRested)
	}
}

// restingFor is the window waiting for old's shard, nil when none is or it is
// of another read.
func restingFor(old *callFile) *callFile {
	restingRevisions.Lock()
	defer restingRevisions.Unlock()
	if st := restingRevisions.byPath[old.Path].st; st != nil && st.Off == old.Off && st.ContentHash == old.ContentHash {
		return st
	}
	return nil
}

// removeCallRevisions takes away path's window, on disk and waiting.
func removeCallRevisions(path string) {
	revWrites.Lock()
	defer revWrites.Unlock()
	dropResting(path)
	_ = os.Remove(callRevisionsPath(path))
}

// dropResting forgets path's window waiting to be written.
func dropResting(path string) {
	r := &restingRevisions
	r.Lock()
	defer r.Unlock()
	r.weight -= r.byPath[path].weight
	delete(r.byPath, path)
}

// writeRested writes the windows whose session has gained no line for
// revRest, and comes again for the others.
func writeRested() { writeResting(time.Now()) }

// writeResting writes the windows due by now, every one at the zero time.
func writeResting(now time.Time) {
	r := &restingRevisions
	r.Lock()
	var due []restingRevision
	var next time.Time
	for _, w := range r.byPath {
		if now.IsZero() || !w.due.After(now) {
			due = append(due, w)
		} else if next.IsZero() || w.due.Before(next) {
			next = w.due
		}
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if !next.IsZero() {
		r.timer = time.AfterFunc(next.Sub(now), writeRested)
	}
	r.Unlock()
	for _, w := range due {
		w.write()
	}
}

// write writes w when it is still the window waiting for its session. It
// waits on until it is on disk: a read in between finds it in one or the
// other.
func (w restingRevision) write() {
	revWrites.Lock()
	defer revWrites.Unlock()
	r, st := &restingRevisions, w.st
	still := func() bool { return r.byPath[st.Path].st == st }
	r.Lock()
	ok := still()
	r.Unlock()
	if !ok {
		return
	}
	putCallRevisions(st, w.file)
	r.Lock()
	if still() {
		r.weight -= r.byPath[st.Path].weight
		delete(r.byPath, st.Path)
	}
	r.Unlock()
}
