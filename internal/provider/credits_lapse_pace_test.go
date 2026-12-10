package provider

import (
	"math"
	"testing"
	"time"
)

// #9706 (bitssly, plugins#2298): under Use before expiry, a window with no
// reset and no span that tells when its soonest credits lapse was taken
// to run a week, so a 小浣熊 purchase with a third left that keeps for 345
// days had a pace (33/168h) above daily credits ending this week. None of
// what it has left is lost before its soonest credits lapse, so it goes
// by those days. One that lapses within the week, one with a reset, and
// one that tells no expiry are as before.
func TestKeptCreditsPaceByTheirLapse(t *testing.T) {
	now := time.Now()
	const model = "sensenova-v6.5-pro"
	credits := func(left, of float64, lapse time.Duration, lapsing float64) Allowance {
		at := now.Add(lapse)
		return allowanceOf([]QuotaWindow{{Name: "Credits", Used: 100 * (of - left) / of, Amount: of - left, Limit: of, Unit: "credits", RunsOutAt: &at, RunsOut: lapsing}}, now)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }

	keeps := 345 * 24 * time.Hour
	b := credits(12037, 36500, keeps, 12037)
	pb, due := b.Pace(model, now)
	if want := 100 * 12037 / 36500.0 / keeps.Hours(); !near(pb, want) {
		t.Fatalf("B: pace %v, want %v (its share left over the days until it lapses)", pb, want)
	}
	if !due.Equal(now.Add(keeps)) {
		t.Fatalf("B: due %v, want its lapse", due)
	}
	a := credits(1617, 25500, 92*time.Hour, 26)
	c := credits(1035, 12100, 95*time.Hour, 135)
	pa, _ := a.Pace(model, now)
	pc, _ := c.Pace(model, now)
	if !near(pa, 100*1617/25500.0/weekSpan.Hours()) || !near(pc, 100*1035/12100.0/weekSpan.Hours()) {
		t.Fatalf("lapsing within the week: A %v, C %v, want a week's", pa, pc)
	}
	if pb >= pa || pb >= pc {
		t.Fatalf("B %v before A %v / C %v: credits that keep for months ahead of those ending this week", pb, pa, pc)
	}

	// told no expiry: a week, as before
	n := allowanceOf([]QuotaWindow{{Name: "Credits", Used: 67, Unit: "credits"}}, now)
	if p, _ := n.Pace(model, now); !near(p, 33/weekSpan.Hours()) {
		t.Fatalf("no expiry: pace %v, want a week's", p)
	}
	// a reset decides it: until the reset, as before
	resets, lapse := now.Add(30*24*time.Hour), now.Add(keeps)
	r := allowanceOf([]QuotaWindow{{Name: "Credits", Used: 67, ResetsAt: &resets, RunsOutAt: &lapse, RunsOut: 1}}, now)
	if p, _ := r.Pace(model, now); !near(p, 33/(30*24.0)) {
		t.Fatalf("with a reset: pace %v, want until the reset", p)
	}
}
