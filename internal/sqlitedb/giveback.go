package sqlitedb

import (
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
)

// SQLite's memory isn't Go's: it comes from libc's allocator, which maps it
// in 64 KB regions and keeps the empty ones for the next read, up to 4 MB
// plus the most that was ever in use at once. It never gives them back on
// its own, and on macOS its MADV_DONTNEED is only a hint, so four reads of
// a session store at once left tens of MB behind for as long as magpie ran.
//
// GiveBack returns the empty regions to the system. One with anything still
// in it stays, so an open database is untouched. The looks below call it for
// a database read and closed; one that was open for longer calls it once it
// is closed.
func GiveBack() error {
	mu := allocLock()
	mu.Lock()
	defer mu.Unlock()
	return allocator.Trim()
}

// The empty regions go back giveBackAfter after a database was opened, not
// when it closes: reads come in bursts, and a burst reuses them. A read may
// still be running then, and nothing says when it closes, so the looks go
// on, each gap twice the last, until one passes giveBackMost. A store read
// over and over is looked at every giveBackAfter.
var (
	giveBackAfter = 30 * time.Second
	giveBackMost  = 4 * time.Minute

	openedSince atomic.Bool // a database was opened since the last look
	lookSet     atomic.Bool // a look is set

	afterFunc = func(d time.Duration, f func()) { time.AfterFunc(d, f) }
)

func init() { sqlite.RegisterConnectionHook(opened) }

func opened(sqlite.ExecQuerierContext, string) error {
	openedSince.Store(true)
	setLook(giveBackAfter)
	return nil
}

func setLook(gap time.Duration) {
	if lookSet.CompareAndSwap(false, true) {
		afterFunc(gap, func() { look(gap) })
	}
}

// look lets the next open set a look of its own before it gives anything
// back, so a database opened while it runs isn't missed.
func look(gap time.Duration) {
	lookSet.Store(false)
	if openedSince.Swap(false) {
		gap = giveBackAfter
	} else {
		gap *= 2
	}
	GiveBack()
	if gap <= giveBackMost {
		setLook(gap)
	}
}
