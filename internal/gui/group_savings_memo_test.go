package gui

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// The sidebar asks for the month's savings each minute. A reading made
// from what the last one was made from (the log, providers, settings,
// the day and each group's priciest member at its price) is that reading
// again, so the log isn't read and priced again; a new call, a new price
// or savedRebuild going by reads it again, and the figures follow.
func TestSavedReadAgainOnlyOnChange(t *testing.T) {
	// a reading is of its day, so the minutes the test steps through stay
	// in one: held at noon, never the real time, which within 25 minutes
	// of midnight stepped into the next day and read again (#10099)
	y, m, d := time.Now().Date()
	now := time.Date(y, m, d, 12, 0, 0, 0, time.Local)
	savingsFixtureAt(t, now)
	if _, known := usage.LogVersion(); !known {
		t.Fatal("the fixture's log can't say it is unchanged")
	}
	reads := func(at time.Time) (int64, routingSaving, map[string]groupSaving) {
		before := savedPasses.Load()
		r := routingSavings(at, usage.Month)
		g := groupSavings(at)
		return savedPasses.Load() - before, r, g
	}
	n, r0, g0 := reads(now)
	// the month has the call of 8 days ago too
	if n != 2 || r0.Calls != 3 || g0["mix"].Calls != 2 {
		t.Fatalf("first reading: %d reads, %d calls, groups %+v", n, r0.Calls, g0)
	}
	// minutes later, nothing changed: no read of the log
	for _, m := range []int{2, 4, 9} {
		if n, r, g := reads(now.Add(time.Duration(m) * time.Minute)); n != 0 || r.Calls != 3 || g["mix"].Calls != 2 {
			t.Fatalf("+%dm, nothing changed: %d reads, %d calls", m, n, r.Calls)
		}
	}
	// a new call: read again, and counted
	usage.Append(usage.Record{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 1_000_000, Status: 200, Time: now})
	if n, r, g := reads(now.Add(11 * time.Minute)); n != 2 || r.Calls != 4 || g["mix"].Calls != 3 {
		t.Fatalf("after a call: %d reads, %d calls, mix %+v", n, r.Calls, g["mix"])
	}
	if n, _, _ := reads(now.Add(13 * time.Minute)); n != 0 {
		t.Fatalf("+13m, nothing changed: %d reads", n)
	}
	// the priciest member's price changes: read again, at the new price
	set := settings.Load()
	mp := set.ModelPrices["dear/m-dear"]
	mp.Output = new(float64(50))
	set.ModelPrices["dear/m-dear"] = mp
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	n, r, _ := reads(now.Add(15 * time.Minute))
	if n != 2 || r.Alone <= r0.Alone {
		t.Fatalf("after a price: %d reads, alone %v (was %v)", n, r.Alone, r0.Alone)
	}
	// savedRebuild after the last read, nothing changed: read again
	if n, _, _ := reads(now.Add(15*time.Minute + savedRebuild)); n != 2 {
		t.Fatalf("savedRebuild on: %d reads", n)
	}
}

// Each part of what a reading is made from tells it apart: in one process
// a call also moves the Stamp, so the log's part is seen alone here (a
// call another magpie logged moves the log only).
func TestSavedFromEachPartCounts(t *testing.T) {
	at := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	price := catalog.Price{Input: 1, Output: 2, Tiers: []catalog.Tier{{Above: 200_000, Input: 2, Output: 4}}}
	f := savedFrom{log: 7, day: "2026-12-12", dearest: map[string]dear{"g": {member: "a/m", price: price, name: "G"}}, made: at}
	same := func(change func(*savedFrom)) bool {
		n := f
		n.dearest = map[string]dear{"g": f.dearest["g"]}
		change(&n)
		return f.same(n, at.Add(time.Minute))
	}
	if !same(func(*savedFrom) {}) {
		t.Fatal("the same parts aren't the same reading")
	}
	for name, change := range map[string]func(*savedFrom){
		"log":    func(n *savedFrom) { n.log++ },
		"day":    func(n *savedFrom) { n.day = "2026-12-13" },
		"member": func(n *savedFrom) { d := n.dearest["g"]; d.member = "b/m"; n.dearest["g"] = d },
		"price": func(n *savedFrom) {
			d := n.dearest["g"]
			d.price.Output = 3
			n.dearest["g"] = d
		},
		"tier": func(n *savedFrom) {
			d := n.dearest["g"]
			d.price.Tiers = []catalog.Tier{{Above: 200_000, Input: 2, Output: 5}}
			n.dearest["g"] = d
		},
		"group": func(n *savedFrom) { n.dearest["h"] = n.dearest["g"] },
	} {
		if same(change) {
			t.Errorf("a new %s is the same reading", name)
		}
	}
	if f.same(f, at.Add(savedRebuild)) || f.same(f, at.Add(-time.Second)) {
		t.Error("a reading is used past savedRebuild, or before it was made")
	}
}
