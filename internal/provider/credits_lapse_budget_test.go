package provider

import (
	"testing"
	"time"
)

// bitssly, plugins#2298: 小浣熊 reports each account's credits as one
// window with no reset and no span (Credits), with when the soonest of
// them expire (runsOutAt: a daily grant, good for seven days), and its
// daily pool beside it, set aside. Credits that expire on their own days
// are a budget, not a rate cap: at 93.7% used they don't hold the account
// back (CapUsed 0), or Smart kept for last the account whose daily
// credits end this week. A span-less window that tells no expiry is still
// taken for a rate cap, and so is one with a span under a day.
func TestExpiringCreditsAreABudget(t *testing.T) {
	now := time.Now()
	soon := now.Add(92 * time.Hour)
	used := 100 * 23883 / 25500.0
	a := allowanceOf([]QuotaWindow{
		{Name: "Daily pool", Used: 100 * 1974 / 3500.0, Amount: 1974, Limit: 3500, Unit: "credits", Aside: true, RunsOutAt: &soon, RunsOut: 26},
		{Name: "Credits", Used: used, Amount: 23883, Limit: 25500, Unit: "credits", RunsOutAt: &soon, RunsOut: 26},
	}, now)
	const model = "sensenova-v6.5-pro"
	if u, _ := a.For(model, now); u != used {
		t.Fatalf("For: %v, want %v", u, used)
	}
	if c := a.CapUsed(model, now); c != 0 {
		t.Fatalf("credits that expire read as a rate cap: CapUsed %v", c)
	}

	// told no expiry: not known to be a budget
	b := allowanceOf([]QuotaWindow{{Name: "Credits", Used: used, Amount: 23883, Limit: 25500, Unit: "credits"}}, now)
	if c := b.CapUsed(model, now); c != used {
		t.Fatalf("no expiry: CapUsed %v, want %v", c, used)
	}
	// a five hours with credits expiring in it is still a rate cap
	five := allowanceOf([]QuotaWindow{{Name: "5 hours", Used: 93, Span: 5 * time.Hour, RunsOutAt: &soon, RunsOut: 1}}, now)
	if c := five.CapUsed(model, now); c != 93 {
		t.Fatalf("five hours: CapUsed %v, want 93", c)
	}
	// one with a reset is judged as before: a span-less window renewing
	// is a cap
	resets := now.Add(3 * time.Hour)
	r := allowanceOf([]QuotaWindow{{Name: "Credits", Used: 93, ResetsAt: &resets, RunsOutAt: &soon, RunsOut: 1}}, now)
	if c := r.CapUsed(model, now); c != 93 {
		t.Fatalf("with a reset: CapUsed %v, want 93", c)
	}
}
