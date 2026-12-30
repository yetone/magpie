package gui

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// The warm-up (warmSessions) reads the whole history as the window opens,
// so that the Sessions and Usage pages find their indexes on disk up to
// date. What it kept in memory went two minutes later, when no page had
// asked. Every open paid for it all the same: over 8.4k sessions a window
// left on its first page took magpie from 49 MB to 186 MB for those
// minutes, 267 MB at the most, and 2.3 s of CPU, where a page first opened
// without it waits 0.2 to 0.9 s longer. So it runs only when the indexes
// may be far behind: written in another format (warmFormats), or not for
// warmFresh. And what it read goes as it ends, unless a page has asked for
// it.

// warmFresh is how old the last warm-up may be before another, so that a
// page's first open has about a day's sessions to catch up with at most.
const warmFresh = 24 * time.Hour

// warmStampPath is the file the last warm-up left: the formats it wrote
// the indexes in, and, by the file's time, when it ended. It is beside the
// indexes, so a cache folder cleared takes it along.
func warmStampPath() string {
	return filepath.Join(filepath.Dir(sessions.CachePath()), "warmed")
}

// warmFormats names the formats of the indexes the warm-up brings up to
// date. It was the build, by its version and its file's size and time, so
// the first window after every update read the whole history again, when
// 80 versions in a row had written the indexes the same way. A format that
// changed is made anew by whoever reads it first: that is worth doing
// before a page asks.
var warmFormats = func() string {
	return usage.IndexFormats() + " " + sessions.IndexFormat() + "\n"
}

// warmDue is whether the indexes may be far behind the history at now.
func warmDue(now time.Time) bool {
	st, err := os.Stat(warmStampPath())
	if err != nil {
		return true
	}
	// a time still to come is a clock that was wrong: not to be trusted
	if age := now.Sub(st.ModTime()); age < 0 || age > warmFresh {
		return true
	}
	b, err := os.ReadFile(warmStampPath())
	return err != nil || string(b) != warmFormats()
}

// stampWarm notes that a warm-up has just ended.
func stampWarm() {
	// one that can't be written has the next open warm up again. The same
	// bytes aren't written a second time, so the time is set by itself: a
	// day after the first warm-up, every open warmed up.
	if path := warmStampPath(); edit.WriteAtomic(path, []byte(warmFormats())) == nil {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
}

// historyAsked is what of the history the pages have asked for: any of the
// Sessions API's reads (askedSessions), and of those that take turns with
// the warm-up (coldTurn), the Sessions ones (askedStats) and the Usage
// ones (askedRequests). Not any read of pageReads': the sidebar asks for
// /api/usage/groups on every page.
var historyAsked atomic.Uint32

const (
	askedSessions uint32 = 1 << iota
	askedStats
	askedRequests
	// askedUsage is the Usage page's Overview (/api/usage), whose totals
	// the index on disk has: none of the calls is needed for it
	askedUsage
)

// letWarmGo lets go of what the warm-up kept that no page has asked for:
// the indexes are on disk, and a page reads what it needs of them. The
// sidebar's Sessions page shows neither the ranges' stats nor the calls,
// and each of the Usage page's two tabs only its own. The calls need none
// of the parsed sessions either (~25 MB for 24,704 files), which stayed
// three minutes after each update with the Usage page open.
func letWarmGo() {
	asked := historyAsked.Load()
	switch {
	case asked == 0:
		forgetHistory()
		return
	case asked&askedSessions == 0:
		if letGoStats() {
			sessions.RestParses() // the Usage page reads none
		}
	case asked&askedStats == 0:
		letGoRanges()
	}
	if asked&askedRequests == 0 {
		usage.ForgetRequests()
	}
}

// pagesAsked is whether a Sessions or Usage page's read is in flight, or
// has ended since pageReads had counted completed of them.
func pagesAsked(completed uint64) bool {
	pageReads.Lock()
	defer pageReads.Unlock()
	return pageReads.n != 0 || pageReads.completed != completed
}

// forgetHistory lets go of what the Sessions and Usage pages keep, and
// says whether there was any.
func forgetHistory() bool {
	stats := letGoStats()
	parses := stats && sessions.ForgetParses()
	return usage.ForgetPages() || stats || parses
}
