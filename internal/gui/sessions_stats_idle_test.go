package gui

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// Once the Sessions page has gone unasked for statsIdle, every range's
// Stats, the overviews, the answers' tags and the gateway projection are
// let go: a long history's were ~15 MB held for good by a window that
// showed another page, or none, and the projection ~90 MB more.
// The next ask is answered as before, from a new read.
func TestIdleStatsLetGo(t *testing.T) {
	sandboxHome(t)
	usage.Append(usage.Record{Time: time.Now().Add(-time.Hour), Agent: "opencode", Session: "idle", Provider: "fake", Model: "m", Input: 10, Status: 200})
	forgetStats()
	t.Cleanup(forgetStats)
	statsIdleTimer.Lock()
	statsIdleTimer.off = false
	statsIdleTimer.Unlock()
	t.Cleanup(func() {
		statsIdleTimer.Lock()
		if statsIdleTimer.t != nil {
			statsIdleTimer.t.Stop()
			statsIdleTimer.t = nil
		}
		statsIdleTimer.off = true
		statsIdleTimer.Unlock()
	})

	before, gen := statsForGen(0)
	statsFor(30)
	writeOverview(httptest.NewRecorder(), 0, "", "", "", "", "", true)
	overviews.Lock()
	had := len(overviews.m)
	overviews.Unlock()
	if had == 0 {
		t.Fatal("the overview asked for was not kept")
	}
	if !usage.GatewaySessionsKept() {
		t.Fatal("the ranges asked for kept no gateway projection")
	}
	statsIdleTimer.Lock()
	armed := statsIdleTimer.t != nil
	statsIdleTimer.Unlock()
	if !armed {
		t.Fatal("an ask for stats armed no idle timer")
	}

	forgetIdleStats()
	statsMemo.Lock()
	n := len(statsMemo.m)
	statsMemo.Unlock()
	overviews.Lock()
	o := len(overviews.m)
	overviews.Unlock()
	statsTags.Lock()
	tags := len(statsTags.m)
	statsTags.Unlock()
	if n != 0 || o != 0 || tags != 0 {
		t.Fatalf("after the idle timer: %d ranges, %d overviews, %d tags kept; want none", n, o, tags)
	}
	// the projection every range's gateway sessions are read out of goes
	// with them: the warm-up builds it at start, and it was kept for good
	if usage.GatewaySessionsKept() {
		t.Fatal("the gateway projection was kept after the idle timer")
	}

	after, gen2 := statsForGen(0)
	if gen2 == gen {
		t.Fatal("the range asked after the idle timer was answered from what it let go")
	}
	if !sameStats(before, after) {
		t.Fatal("the range read again differs from the one let go")
	}
}

// A range being read again behind the page is not let go under it: the
// read would put back a range the memo no longer has.
func TestIdleStatsWaitForABusyRead(t *testing.T) {
	forgetStats()
	t.Cleanup(forgetStats)
	statsFor(0)
	statsMemo.Lock()
	statsMemo.m[0].busy = true
	statsMemo.Unlock()
	t.Cleanup(func() {
		statsMemo.Lock()
		if k := statsMemo.m[0]; k != nil {
			k.busy = false
		}
		statsMemo.Unlock()
	})
	forgetIdleStats()
	statsMemo.Lock()
	kept := statsMemo.m[0] != nil
	statsMemo.Unlock()
	if !kept {
		t.Fatal("a range being read again was let go")
	}
}
