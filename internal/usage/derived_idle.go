package usage

import (
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"
)

// derivedIdle is how long what is kept of each chunk by its serial (its
// message keys, match hints, first time and heat before a cut) stays
// after the last pairing or heatmap that read it, and the gateway
// sessions' projection after the last ask for it. Each is read again from
// the log on the next ask. The chunks' were kept by turns, and with no turn
// while nobody looked they stayed for the life of the process: ~4 MB of
// message keys alone in a real history's idle heap.
const derivedIdle = 3 * time.Minute

// idleKept is something kept that goes once nothing has used it for
// derivedIdle.
type idleKept struct {
	last  atomic.Int64
	armed atomic.Bool
	off   bool
	drop  func() int // lets it go, and says how much of it there was
}

// derivedKept is the per-chunk caches' clock, gatewayKept the gateway
// sessions' projection's. Each has its own: the Requests page asks for the
// heatmap every few seconds, and would hold the projection it never reads.
var derivedKept, gatewayKept idleKept

func init() {
	derivedKept.off, gatewayKept.off = testing.Testing(), testing.Testing()
	derivedKept.drop = dropDerived
	gatewayKept.drop = func() int {
		if ForgetGatewaySessions() {
			return 1
		}
		return 0
	}
}

// derivedUsed notes a read of the per-chunk caches and arms the idle
// check.
func derivedUsed() { derivedKept.used() }

// derivedIdleCheck is the per-chunk caches' check.
func derivedIdleCheck() { derivedKept.check() }

// used notes a use and arms the idle check.
func (k *idleKept) used() {
	if k.off {
		return
	}
	k.last.Store(time.Now().UnixNano())
	if k.armed.CompareAndSwap(false, true) {
		time.AfterFunc(derivedIdle, k.check)
	}
}

// check lets what is kept go once nothing has used it for derivedIdle, or
// looks again when that will be.
func (k *idleKept) check() {
	if k.off { // a test's timer, after it ended
		k.armed.Store(false)
		return
	}
	if left := derivedIdle - time.Since(time.Unix(0, k.last.Load())); left > 0 {
		time.AfterFunc(left, k.check)
		return
	}
	at := time.Now().UnixNano()
	n := k.drop()
	k.armed.Store(false)
	if k.last.Load() > at && k.armed.CompareAndSwap(false, true) {
		time.AfterFunc(derivedIdle, k.check) // used again meanwhile
	}
	if n > 0 {
		debug.FreeOSMemory()
	}
}

// dropDerived lets go of what is kept of every chunk by its serial and
// says how many were kept.
func dropDerived() int {
	n := dropChunkParts()
	if restVias() {
		n++
	}
	return n
}

// dropChunkParts is dropDerived but for the ways out.
func dropChunkParts() int {
	n := 0
	msgKeys.Lock()
	n += len(msgKeys.by)
	msgKeys.by = nil
	msgKeys.Unlock()
	matchHints.Lock()
	n += len(matchHints.by)
	matchHints.by = nil
	matchHints.Unlock()
	firsts.Lock()
	n += len(firsts.by)
	firsts.by = map[uint64]chunkFirst{} // written below an unlock, never nil
	firsts.Unlock()
	heatBefores.Lock()
	n += len(heatBefores.by)
	heatBefores.by = nil
	heatBefores.Unlock()
	n += dropNears()
	n += dropEffortPeriods()
	n += dropDigestTurns()
	return n
}

// dropDigestTurns lets go of the serials sourceDigest met this turn and
// the one before (577 KB of a real history's idle heap). They only order
// which digests heat-digests.bin keeps first when there are more than it
// holds; what was made is written out before they go.
func dropDigestTurns() int {
	sourceDigestsSave()
	d := &sourceDigests
	d.Lock()
	defer d.Unlock()
	if len(d.made) != 0 { // made meanwhile: written with them next time
		return 0
	}
	n := len(d.by) + len(d.last)
	d.by, d.last = nil, nil
	return n
}

// dropEffortPeriods lets go of every period's kept CodexModelEffort answer
// but one being built: each thread's consumption by model, ~7 MB of a real
// history's idle heap after one visit to the Sessions page. The next ask
// builds it again, waiting for it as a first ask does. The effort before
// the last few days (effortOlds, ~2 MB more) goes too when no build is
// under way: it is in effort-v1.json, read back by the next build.
func dropEffortPeriods() int {
	n := 0
	if codexEffortBuilding.TryLock() {
		n += len(effortOlds)
		clear(effortOlds)
		codexEffortBuilding.Unlock()
	}
	codexEffort.Lock()
	defer codexEffort.Unlock()
	for p, e := range codexEffort.periods {
		if e.building == nil {
			delete(codexEffort.periods, p)
			n++
		}
	}
	return n
}

// ForgetPages lets go at once of what the Requests page and its heatmap
// keep for their next ask: the chunks (as requestForget does) and what is
// kept of each by its serial (as derivedIdle does). The app calls it once
// its page has gone away, closed or hidden, so that what a visit read
// goes in seconds, not the 7 minutes the idle timers take; the next visit
// reads the chunks back from the file of them. Says whether anything went.
func ForgetPages() bool {
	n := ForgetRequests()
	return restVias() || n
}

// ForgetRequests is ForgetPages but for the requests' ways out (Vias),
// which the Sessions page's list reads and no page of the calls does.
func ForgetRequests() bool {
	idx := &requestCache
	idx.Lock()
	n := len(idx.chunks)
	if idx.idle != nil {
		idx.idle.Stop()
		idx.idle = nil
	}
	if idx.forget != nil {
		idx.forget.Stop()
		idx.forget = nil
	}
	idx.trim(0)
	idx.Unlock()
	n += dropChunkParts()
	return n > 0
}
