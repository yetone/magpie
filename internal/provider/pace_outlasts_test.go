package provider

import (
	"math"
	"testing"
	"time"
)

// yegetables (plugins#1731): a WorkBuddy China-site free account's Total
// credits, 1,552.83 of 3,600 used, renew with the plan's credits 25.2
// hours away, but the plan's 500 are all spent: what the Total has left
// is the extra credits, 2,047.17 of them, which outlast that reset and
// end on their own days, the soonest 37.83 on 12-08. Use before expiry
// spread the whole 56.9% left over the 25.2 hours (2.26%/h) and sent the
// account first all day, though nothing of it is lost at the reset. The
// pace is what of the outlasting part runs out, per hour until it does;
// Smart's renewal is that run-out, not the reset.
func TestPaceSpreadsOnlyWhatTheResetLoses(t *testing.T) {
	now := time.Date(2026, 11, 29, 14, 47, 0, 0, time.UTC) // 22:47 in UTC+8
	reset := time.Date(2026, 11, 30, 15, 59, 59, 0, time.UTC)
	runsOut := time.Date(2026, 12, 8, 16, 0, 1, 0, time.UTC)
	month := 31*24*time.Hour - time.Second
	plan := QuotaWindow{Name: "Credits", Used: 100, Amount: 500, Limit: 500, Unit: "credits", ResetsAt: &reset, Span: month, Aside: true}
	extra := QuotaWindow{Name: "Extra credits", Used: 100 * 1052.83 / 3100, Amount: 1052.83, Limit: 3100, Unit: "credits", RunsOutAt: &runsOut, RunsOut: 37.83, Aside: true}
	total := QuotaWindow{Name: "Total credits", Used: 100 * 1552.83 / 3600, Amount: 1552.83, Limit: 3600, Unit: "credits", ResetsAt: &reset, Span: month,
		RunsOutAt: &runsOut, RunsOut: 37.83, Outlasts: 3100 - 1052.83}
	a := allowanceOf([]QuotaWindow{plan, extra, total}, now)
	if len(a) != 1 || a[0].Outlasts != total.Outlasts {
		t.Fatalf("the Total alone, with what outlasts its reset: %+v", a)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	lapses := 100 * 37.83 / 3600 / runsOut.Sub(now).Hours() // ~0.005%/h
	if p, due := a.Pace("glm-5.1", now); !near(p, lapses) || !due.Equal(runsOut) {
		t.Fatalf("pace %v by %v, want %v by %v (the whole left per hour to the reset is %v)", p, due, lapses, runsOut, (100-total.Used)/reset.Sub(now).Hours())
	}
	if r := a.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(runsOut) {
		t.Fatalf("Smart's renewal %v, want the run-out %v", r, runsOut)
	}

	// the plan's 400 left are lost at the reset: those alone, per hour
	// until it
	b := Allowance{a[0]}
	b[0].Used, b[0].Amount = 100*1152.83/3600, 1152.83
	if p, due := b.Pace("glm-5.1", now); !near(p, 100*400/3600.0/reset.Sub(now).Hours()) || !due.Equal(reset) {
		t.Fatalf("plan's credits left: pace %v by %v", p, due)
	}
	if r := b.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(reset) {
		t.Fatalf("plan's credits left: renewal %v", r)
	}

	// nothing runs out after it: nothing is lost, and the renewal is
	// not known
	c := Allowance{a[0]}
	c[0].RunsOut, c[0].RunsOutLeft = time.Time{}, 0
	if p, due := c.Pace("glm-5.1", now); p != 0 || !due.Equal(reset) {
		t.Fatalf("nothing running out: pace %v by %v", p, due)
	}
	if r := c.Renewal("glm-5.1", now); len(r) != 1 || !r[0].IsZero() {
		t.Fatalf("nothing running out: renewal %v", r)
	}

	// a window that doesn't say: all its left is lost at the reset, as
	// before, and what runs out after it is not counted
	d := Allowance{a[0]}
	d[0].Outlasts = 0
	if p, due := d.Pace("glm-5.1", now); !near(p, (100-total.Used)/reset.Sub(now).Hours()) || !due.Equal(reset) {
		t.Fatalf("not told: pace %v by %v", p, due)
	}
	if r := d.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(reset) {
		t.Fatalf("not told: renewal %v", r)
	}
	// and a window used up still renews at its reset
	d[0].Used = 100
	if r := d.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(reset) {
		t.Fatalf("used up: renewal %v", r)
	}
}

// joeshen2021 (plugins#1498): a WorkBuddy account whose plan's 500
// credits are all spent, resetting 12-01 00:00, with 966.82 of its 4,829
// extra credits used, the soonest of them expiring 12-01 23:30. Every
// extra credit it has left outlasts the reset, so nothing is lost there,
// but the plugin reads what is left from the summary and what outlasts
// the reset from the packages' precise counts, and the two can be a few
// millionths of a credit apart. That kept the reset as its renewal, and
// Free quota by expiry kept it first beside accounts whose plan's
// credits are still to lose at 00:00. Less than a hundredth of a credit
// lost is nothing; a real share lost at the reset still renews it there.
func TestRenewalTakesAFewMillionthsLostAsNothing(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 35, 0, 0, time.UTC) // 20:35 in UTC+8
	reset := time.Date(2026, 11, 30, 15, 59, 59, 0, time.UTC)
	runsOut := time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)
	month := 31*24*time.Hour - time.Second
	plan := QuotaWindow{Name: "Credits", Used: 100, Amount: 500, Limit: 500, Unit: "credits", ResetsAt: &reset, Span: month, Aside: true}
	extra := QuotaWindow{Name: "Extra credits", Used: 100 * 966.82 / 4829, Amount: 966.82, Limit: 4829, Unit: "credits", RunsOutAt: &runsOut, RunsOut: 120.5, Aside: true}
	// what the packages' precise counts say outlasts the reset:
	// 3,862.1799965 where the summary says 3,862.18 left
	total := QuotaWindow{Name: "Total credits", Used: 100 * 1466.82 / 5329, Amount: 1466.82, Limit: 5329, Unit: "credits", ResetsAt: &reset, Span: month,
		RunsOutAt: &runsOut, RunsOut: 120.5, Outlasts: 3862.1799965}
	a := allowanceOf([]QuotaWindow{plan, extra, total}, now)
	if len(a) != 1 {
		t.Fatalf("the Total alone: %+v", a)
	}
	if r := a.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(runsOut) {
		t.Fatalf("renewal %v, want the extra credits' expiry %v, not the reset %v", r, runsOut, reset)
	}
	if p, due := a.Pace("glm-5.1", now); !due.Equal(runsOut) || p > 100*120.5/5329/runsOut.Sub(now).Hours()+1e-9 {
		t.Fatalf("pace %v by %v, want what expires %v, per hour until then", p, due, runsOut)
	}
	// the same with the two counts exactly equal, and a hundredth of a
	// credit short: both lose nothing that counts
	for _, out := range []float64{4829 - 966.82, 3862.1700001} {
		b := Allowance{a[0]}
		b[0].Outlasts = out
		if r := b.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(runsOut) {
			t.Fatalf("outlasts %v: renewal %v, want %v", out, r, runsOut)
		}
	}
	// a hundredth of a credit or more lost at the reset still renews
	// it there
	for _, out := range []float64{3862.165, 3862.18 - 0.5, 3000} {
		b := Allowance{a[0]}
		b[0].Outlasts = out
		if r := b.Renewal("glm-5.1", now); len(r) != 1 || !r[0].Equal(reset) {
			t.Fatalf("outlasts %v: renewal %v, want the reset %v", out, r, reset)
		}
	}
}
