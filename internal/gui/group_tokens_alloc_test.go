package gui

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// The Routing page's tokens and savings read 35 days of calls each minute
// it is open. A call costs what reading it costs and little more: its
// group is read once a ref, not once a call (a stat of the groups file
// each), and its day is found without spelling its date.
func TestGroupPassesAllocateLittleACall(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	savingsFixture(t)
	now := time.Now()
	const calls = 4000
	reqs := []string{"group/mix", "group/mix:high", "group/solo", "cheap/m-cheap"}
	for i := range calls {
		usage.Append(usage.Record{Requested: reqs[i%len(reqs)], Provider: "cheap", Model: "m-cheap",
			Input: 1000 + i, Output: 100, Status: 200,
			Time: now.Add(-time.Duration(calls-i) * 13 * 24 * time.Hour / calls)})
	}
	sumGroupTokens(now)
	tokens := testenv.AllocsPerRun(3, func() { sumGroupTokens(now) })
	if len(dearNow(now)) == 0 {
		t.Fatal("no group priced")
	}
	// a reading of every call of the month, nothing kept to go on from
	savings := testenv.AllocsPerRun(3, func() {
		routingSaved.Lock()
		routingSaved.out = nil
		routingSaved.Unlock()
		routingSavings(now, usage.Month)
	})
	t.Logf("%d calls: tokens %.0f allocations, savings %.0f", calls, tokens, savings)
	// ~5,200 and ~2,800 now, the page's own reads with them; ~23,000 and
	// ~18,000 when each call was a stat and a date's string
	if tokens > 2*calls {
		t.Errorf("group tokens: %.0f allocations for %d calls", tokens, calls)
	}
	if savings > calls {
		t.Errorf("group savings: %.0f allocations for %d calls", savings, calls)
	}
}
