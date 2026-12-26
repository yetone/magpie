package sessions

import (
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/dirent"
)

// cacheIdle is how long the parses of every session file stay in memory
// after the last read of them. They are kept on disk too (sessions.json,
// written saveGap or pollSaveGap after a change), and they were the largest thing magpie
// held while nobody looked: ~14.5 MB of a 58 MB idle heap for a real
// history of 24.6 MB on disk, kept for the life of the process after one
// visit to the Sessions or Usage page. Read again, they come back from
// the file, with no session file read.
const cacheIdle = 3 * time.Minute

var cacheKept struct {
	last  atomic.Int64
	armed atomic.Bool
	off   bool
}

func init() { cacheKept.off = testing.Testing() }

// cacheDrops counts the times the parses were let go, for the tests.
var cacheDrops atomic.Int64

// cacheUsed notes a read of the parses and arms the idle check. mu is held.
func cacheUsed() {
	if cacheKept.off {
		return
	}
	cacheKept.last.Store(time.Now().UnixNano())
	if cacheKept.armed.CompareAndSwap(false, true) {
		time.AfterFunc(cacheIdle, cacheIdleCheck)
	}
}

// cacheIdleCheck lets the parses go once nothing has read them for
// cacheIdle, or looks again when that will be.
func cacheIdleCheck() {
	if left := cacheIdle - time.Since(time.Unix(0, cacheKept.last.Load())); left > 0 {
		time.AfterFunc(left, cacheIdleCheck)
		return
	}
	at := time.Now().UnixNano()
	if !dropIdleCache() {
		time.AfterFunc(cacheIdle, cacheIdleCheck)
		return
	}
	cacheKept.armed.Store(false)
	if cacheKept.last.Load() > at && cacheKept.armed.CompareAndSwap(false, true) {
		time.AfterFunc(cacheIdle, cacheIdleCheck) // read again meanwhile
	}
	debug.FreeOSMemory()
}

// dropIdleCache lets go of the parses in memory when nothing is reading
// or about to change them, once what was parsed since the last save is
// on disk. It says whether it did, or there was nothing to let go.
func dropIdleCache() bool { return dropCache(cacheIdle) }

// ForgetParses lets the parses go now, not cacheIdle after the last read:
// the app's page has gone from view and asked nothing since (the gui's
// pageAwayFor). What a page opened on the app's start had the warm-up
// parse (~40 MB live for a real history) otherwise stayed three minutes
// after it closed. It says whether they went, or there were none.
//
// Codex's identities and the folders' listings go with them, or without them
// after a page that had no parses loaded (the Usage page).
func ForgetParses() bool {
	mu.Lock()
	had := loaded
	mu.Unlock()
	if had {
		return dropCache(0)
	}
	if !codexRows.drop() {
		return false
	}
	forgetListings()
	return true
}

// RestParses lets the parses go now, as if nothing had read them for
// cacheIdle: the app's warm-up read them, and no page asked for one. The
// identities and the listings stay while a page asks for those. It says
// whether there were any parses to let go.
func RestParses() bool {
	mu.Lock()
	had := loaded
	mu.Unlock()
	return had && dropCache(time.Nanosecond)
}

// dropCache is dropIdleCache with the time nothing must have read the
// parses for: idle, or none at all.
func dropCache(idle time.Duration) bool {
	saved() // what the next read loads is what is in memory now
	// the identities and the listings stay while a page still asks for them
	rowsKept := idle > 0 && !cacheKept.off && codexRowsRested() < cacheIdle
	gone, had := dropParses(idle, rowsKept)
	if gone && had && !rowsKept {
		codexRows.drop() // takes its own lock, so not under mu
		forgetListings()
	}
	return gone
}

// dropParses is dropCache for the parses alone. With late, what they know of
// files older than their last line is noted first (noteLateOf). It says
// whether they are gone, and whether there were any.
func dropParses(idle time.Duration, late bool) (gone, had bool) {
	mu.Lock()
	defer mu.Unlock()
	if !loaded {
		return true, false
	}
	if idle > 0 && time.Since(time.Unix(0, cacheKept.last.Load())) < idle {
		return false, true // read while the save was written
	}
	saving.Lock()
	pending := saving.running || saving.next != nil || saving.failed
	saving.Unlock()
	if pending || len(parsing) > 0 || len(overlaid) > 0 || len(behind) > 0 {
		return false, true
	}
	if late {
		noteLateOf(cache)
	}
	cache, loaded = map[string]*state{}, false
	cacheGeneration++ // a refresh still holding the old generation drops its parses
	forgetKeptStats()
	forgetKeptList()
	cacheDrops.Add(1)
	return true, true
}

// forgetListings lets go of what is made again from the parses or the folders
// on the next read: Codex's thread identities (~3.5 MB), and each Codex day
// folder's rollouts and every folder's listing as last read (~5.5 MB).
func forgetListings() {
	codexIdentityMemo.Lock()
	codexIdentityMemo.kept = nil
	codexIdentityMemo.Unlock()
	callSourceList.Store(nil) // made from both (~4 MB)
	rolloutsSeen.Clear()
	forgetListsKept() // each lister's last list (~5 MB)
	ccListed.Clear()  // every Claude Code file's path and key (~2 MB)
	dirent.Forget()
}
