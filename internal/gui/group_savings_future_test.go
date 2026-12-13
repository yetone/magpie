package gui

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// Routing's savings leave out a call stamped past the period's end, as the
// usage pages do (#10031): a group's 7 and 30 days, and the sidebar's,
// count it on its own day; all counts it now.
func TestSavingsLeaveFutureCallsOut(t *testing.T) {
	dearFixture(t, 2, 3, 1)
	now := time.Now()
	usage.Append(usage.Record{Requested: "group/g0", Provider: "p0", Model: "m0", Input: 1000, Output: 100, Time: now.Add(48 * time.Hour), Status: 200})
	calls := func(p usage.Period) int {
		for _, g := range routingSavings(now, p).Groups {
			if g.ID == "g0" {
				return g.Calls
			}
		}
		return 0
	}
	for p, want := range map[usage.Period]int{usage.Week: 1, usage.Month: 1, usage.All: 2} {
		if got := calls(p); got != want {
			t.Errorf("%s: %d calls saved on, want %d", p, got, want)
		}
	}
	if got := groupSavings(now)["g0"].Calls; got != 1 {
		t.Errorf("the sidebar's week: %d calls, want 1", got)
	}
}
