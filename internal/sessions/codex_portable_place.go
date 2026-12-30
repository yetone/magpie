package sessions

import (
	"os"
	"sync"
	"time"
)

// A pass over the Codex rollouts looks at each one written since the pass
// before, every ten minutes, and read it whole: a thread that has gone on
// for days, a few lines longer each time, was read from its first line on
// every pass (245 MB of one on a live magpie, and 3 to 4 billion
// instructions). Codex only ever adds to a rollout, so a pass goes on from
// the line the one before got to.

// portPlace is a place in a rollout: every line before it was looked at and
// needs no change, and what those lines said that the ones after go by.
type portPlace struct {
	off    int64 // where the next line begins
	meta   bool  // a session_meta was seen, and the first said
	paged  bool  // the history is paginated
	theirs bool  // the thread was begun on another provider of the user's own
}

// portLookFrom is the shortest rollout whose place is kept: a shorter one
// is read whole in no time. portLookFor is how long the place of one no
// pass has looked at since is.
const (
	portLookFrom = 256 << 10
	portLookFor  = 24 * time.Hour
)

// portLooks holds the places passes got to, while magpie runs.
var portLooks = portPlaces{by: map[portLookKey]portLook{}}

type portPlaces struct {
	sync.Mutex
	by map[portLookKey]portLook
}

// portLookKey is a rollout and the kind of pass (PortCodexRolloutsLeft
// changes lines the other leaves as they are).
type portLookKey struct {
	path string
	left bool
}

type portLook struct {
	portPlace
	tail *tail       // the file up to off, as it was read
	file os.FileInfo // the file itself: one written anew is another
	used time.Time
}

// of is the place to begin at in the rollout at path, fi its file now: the
// top, unless the file is the one a pass looked at before, with more after
// what that pass read, if anything.
func (l *portPlaces) of(path string, left bool, fi os.FileInfo) *portPlace {
	// Windows reads a file's identity only when it is asked for: asked
	// now, not after the file was written anew
	os.SameFile(fi, fi)
	key := portLookKey{path, left}
	l.Lock()
	was, ok := l.by[key]
	l.Unlock()
	if ok && os.SameFile(was.file, fi) && was.tail.holds(path) {
		at := was.portPlace
		return &at
	}
	if ok {
		l.drop(path, left)
	}
	return &portPlace{}
}

// keep notes that a pass got to at in the rollout at path, whose file was
// fi before it was read. Only one that is still growing, or that a Codex
// holds open (held: looked at every pass until it is let go), is worth it:
// the first pass on a machine looks at every rollout there is.
func (l *portPlaces) keep(path string, left bool, fi os.FileInfo, at *portPlace, held bool) {
	key, now := portLookKey{path, left}, time.Now()
	if packed(path) || at.off < portLookFrom || !held && now.Sub(fi.ModTime()) > portLookFor {
		return
	}
	l.Lock()
	was, ok := l.by[key]
	l.Unlock()
	t := was.tail
	if !ok || was.off != at.off {
		t = markTail(path, at.off, 0, at.off)
	}
	l.Lock()
	defer l.Unlock()
	for k, v := range l.by {
		if now.Sub(v.used) > portLookFor {
			delete(l.by, k)
		}
	}
	if t == nil {
		delete(l.by, key)
		return
	}
	l.by[key] = portLook{portPlace: *at, tail: t, file: fi, used: now}
}

// drop forgets the place in the rollout at path.
func (l *portPlaces) drop(path string, left bool) {
	l.Lock()
	delete(l.by, portLookKey{path, left})
	l.Unlock()
}
