package sessions

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// A Cursor store with a live -wal is read from a copy (see openCursorStore).
// Cursor's editor keeps every chat in one state.vscdb, often several GB, and
// a listing, the stats, the manage page, a transcript and a search over its
// chats each opened it again, so one visit to Sessions wrote the whole file
// to the temp folder five or more times (#1988). A copy of a large store is
// now kept while the store and its -wal are unchanged and shared by every
// reader, and is removed cursorSnapLinger after its last reader lets go.
var (
	cursorSnapLinger       = 30 * time.Second
	cursorSnapMin    int64 = 16 << 20
	// a magpie-cursor-* folder older than this is a copy a killed magpie
	// left behind; a shared copy in use is touched on every reuse
	cursorSnapStale      = time.Hour
	cursorSnapSweepEvery = 10 * time.Minute
	cursorSnapRetryWait  = 15 * time.Second
	cursorSnapRemoveHook = os.RemoveAll
	cursorCopies         atomic.Int64
	// editor and desktop-app stores read in place beside a live writer
	cursorInPlace atomic.Int64
	// false only in a test of the copy path
	cursorReadInPlace = true
)

type cursorSnap struct {
	path, dir, stamp string
	db               *sql.DB
	users            int
	last             time.Time
	gone             bool
}

var cursorSnaps struct {
	sync.Mutex
	m         map[string]*cursorSnap
	sweep     sync.Once
	lastSweep time.Time
	pending   map[string]struct{}
	retrying  bool
}

// cursorStamp names a store's state by its and its -wal's size and time.
func cursorStamp(path string) (stamp string, size int64, ok bool) {
	for _, side := range []string{"", "-wal"} {
		fi, err := os.Stat(path + side)
		if err != nil {
			return "", 0, false
		}
		stamp += fmt.Sprintf("%d/%d;", fi.Size(), fi.ModTime().UnixNano())
		size += fi.Size()
	}
	return stamp, size, true
}

// sharedCursorStore hands out the kept copy of path while stamp still
// matches, and makes one otherwise.
func sharedCursorStore(path, stamp string, open func(string, string) (*sql.DB, error)) (*sql.DB, func(), error) {
	var stale *cursorSnap
	cursorSnaps.Lock()
	if s := cursorSnaps.m[path]; s != nil {
		if s.stamp == stamp {
			s.users++
			now := time.Now()
			os.Chtimes(s.dir, now, now)
			rel := s.release()
			cursorSnaps.Unlock()
			return s.db, rel, nil
		}
		delete(cursorSnaps.m, path)
		s.gone = true
		if s.users == 0 {
			stale = s
		}
	}
	cursorSnaps.Unlock()
	if stale != nil {
		stale.drop()
	}
	db, dir, err := snapshotCursorStore(path, open)
	if err != nil {
		return nil, nil, err
	}
	s := &cursorSnap{path: path, dir: dir, stamp: stamp, db: db, users: 1}
	var replaced *cursorSnap
	cursorSnaps.Lock()
	if cursorSnaps.m == nil {
		cursorSnaps.m = map[string]*cursorSnap{}
	}
	if prev := cursorSnaps.m[path]; prev != nil {
		prev.gone = true
		if prev.users == 0 {
			replaced = prev
		}
	}
	cursorSnaps.m[path] = s
	rel := s.release()
	cursorSnaps.Unlock()
	if replaced != nil {
		replaced.drop()
	}
	return db, rel, nil
}

func (s *cursorSnap) release() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			cursorSnaps.Lock()
			s.users--
			s.last = time.Now()
			if s.users > 0 {
				cursorSnaps.Unlock()
				return
			}
			if s.gone {
				cursorSnaps.Unlock()
				s.drop()
				return
			}
			linger := cursorSnapLinger
			cursorSnaps.Unlock()
			time.AfterFunc(linger, func() {
				cursorSnaps.Lock()
				if s.gone || s.users > 0 || time.Since(s.last) < cursorSnapLinger {
					cursorSnaps.Unlock()
					return
				}
				if cursorSnaps.m[s.path] == s {
					delete(cursorSnaps.m, s.path)
				}
				s.gone = true
				cursorSnaps.Unlock()
				s.drop()
			})
		})
	}
}

func (s *cursorSnap) drop() {
	s.db.Close()
	removeSnapDir(s.dir)
}

// removeSnapDir removes a temporary magpie-cursor-* snapshot directory. On
// Windows, antivirus scanners or delayed SQLite handle release can transiently
// lock a freshly copied multi-GB store.db (-shm) right after db.Close(), so
// failed removals are retried shortly and queued in cursorSnaps.pending rather
// than leaked in %TEMP% (#10951).
func removeSnapDir(dir string) {
	if dir == "" {
		return
	}
	if tryRemoveSnapDir(dir) {
		drainPendingSnapRemovals()
		return
	}
	queuePendingSnapRemoval(dir)
}

func snapRemoveFn() func(string) error {
	cursorSnaps.Lock()
	fn := cursorSnapRemoveHook
	cursorSnaps.Unlock()
	return fn
}

func tryRemoveSnapDir(dir string) bool {
	rm := snapRemoveFn()
	for i, wait := range []time.Duration{0, 25 * time.Millisecond, 75 * time.Millisecond} {
		if i > 0 {
			time.Sleep(wait)
		}
		if err := rm(dir); err == nil {
			return true
		}
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return true
		}
	}
	return false
}

func queuePendingSnapRemoval(dir string) {
	cursorSnaps.Lock()
	if cursorSnaps.pending == nil {
		cursorSnaps.pending = map[string]struct{}{}
	}
	cursorSnaps.pending[dir] = struct{}{}
	startTimer := !cursorSnaps.retrying
	if startTimer {
		cursorSnaps.retrying = true
	}
	wait := cursorSnapRetryWait
	cursorSnaps.Unlock()
	if startTimer {
		time.AfterFunc(wait, retryPendingSnapRemovals)
	}
}

func retryPendingSnapRemovals() {
	drainPendingSnapRemovals()
	cursorSnaps.Lock()
	more := len(cursorSnaps.pending) > 0
	if !more {
		cursorSnaps.retrying = false
	}
	wait := cursorSnapRetryWait
	cursorSnaps.Unlock()
	if more {
		time.AfterFunc(wait, retryPendingSnapRemovals)
	}
}

func drainPendingSnapRemovals() {
	cursorSnaps.Lock()
	if len(cursorSnaps.pending) == 0 {
		cursorSnaps.Unlock()
		return
	}
	dirs := make([]string, 0, len(cursorSnaps.pending))
	for d := range cursorSnaps.pending {
		dirs = append(dirs, d)
	}
	cursorSnaps.Unlock()
	rm := snapRemoveFn()
	var removed []string
	for _, d := range dirs {
		if err := rm(d); err == nil {
			removed = append(removed, d)
		} else if _, serr := os.Stat(d); os.IsNotExist(serr) {
			removed = append(removed, d)
		}
	}
	if len(removed) > 0 {
		cursorSnaps.Lock()
		for _, d := range removed {
			delete(cursorSnaps.pending, d)
		}
		cursorSnaps.Unlock()
	}
}

// maybeSweepCursorSnaps sweeps orphaned magpie-cursor-* directories on first
// use and periodically while magpie stays running, plus drains any snapshot
// directories whose previous removal failed transiently (#10951).
func maybeSweepCursorSnaps() {
	cursorSnaps.sweep.Do(func() {
		sweepCursorSnaps()
		cursorSnaps.Lock()
		cursorSnaps.lastSweep = time.Now()
		cursorSnaps.Unlock()
	})
	cursorSnaps.Lock()
	due := !cursorSnaps.lastSweep.IsZero() && time.Since(cursorSnaps.lastSweep) >= cursorSnapSweepEvery
	if due {
		cursorSnaps.lastSweep = time.Now()
	}
	cursorSnaps.Unlock()
	if due {
		sweepCursorSnaps()
	}
	drainPendingSnapRemovals()
}

// snapshotCursorStore copies path and its -wal into a folder of magpie's
// own, cloning where the file system can so the copy takes no space.
func snapshotCursorStore(path string, open func(string, string) (*sql.DB, error)) (*sql.DB, string, error) {
	maybeSweepCursorSnaps()
	tmp, err := appdir.MkdirTemp("", "magpie-cursor-")
	if err != nil {
		return nil, "", err
	}
	copied := filepath.Join(tmp, "store.db")
	for _, side := range []string{"", "-wal"} {
		if cloneFile(path+side, copied+side) == nil {
			continue
		}
		os.Remove(copied + side)
		if err := copyFile(path+side, copied+side); err != nil {
			removeSnapDir(tmp)
			return nil, "", err
		}
	}
	cursorCopies.Add(1)
	db, err := open(copied, "_pragma=busy_timeout(3000)")
	if err != nil {
		removeSnapDir(tmp)
		return nil, "", err
	}
	return db, tmp, nil
}

// sweepCursorSnaps removes copies an earlier magpie was killed holding,
// skipping any directory still held in cursorSnaps.m.
func sweepCursorSnaps() {
	cursorSnaps.Lock()
	active := make(map[string]struct{}, len(cursorSnaps.m))
	for _, s := range cursorSnaps.m {
		if s != nil && s.dir != "" {
			active[filepath.Clean(s.dir)] = struct{}{}
		}
	}
	cursorSnaps.Unlock()
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), "magpie-cursor-*"))
	rm := snapRemoveFn()
	for _, d := range old {
		if _, inUse := active[filepath.Clean(d)]; inUse {
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() && time.Since(fi.ModTime()) > cursorSnapStale {
			_ = rm(d)
		}
	}

}
