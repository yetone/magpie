package usage

import (
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Musikrv77852 on X: after the 7-day window resets and nothing is used
// yet, the Kimi Code card lost its estimate. It keeps the last window's,
// marked as that window's, until the new one tells its own, and across a
// restart.
func TestWholeKeptAcrossReset(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC))
	kimi := Record{Agent: "claude-code", Provider: "kimi-code", ProviderAccount: "mu@example.com", Status: 200}
	call := func(ago time.Duration, in, out int) {
		r := kimi
		r.Time, r.Model, r.Input, r.Output = now.Add(-ago), "claude-sonnet-4-6", in, out
		Append(r)
	}
	call(9*24*time.Hour, 1, 1) // the log's first call
	call(2*24*time.Hour, 30000, 10000)
	week := 7 * 24 * time.Hour
	card := func(at time.Time, used float64, resets time.Duration) []provider.SubscriptionQuota {
		end := at.Add(resets)
		return []provider.SubscriptionQuota{{Provider: "kimi-code", User: "mu@example.com", Windows: []provider.QuotaWindow{{Name: "7 days", Used: used, ResetsAt: &end, Span: week}}}}
	}
	got := WithWindowHolds(card(now, 40, 5*24*time.Hour), now)[0].Windows[0]
	if got.Holds == nil || got.Holds.PrevAt != nil || got.Holds.Tokens != 100000 {
		t.Fatalf("this window: %+v, want 100000 tokens, not carried", got.Holds)
	}

	later := now.Add(5*24*time.Hour + time.Hour) // reset passed, nothing used
	for _, used := range []float64{0, 2} {
		w := WithWindowHolds(card(later, used, week-time.Hour), later)[0].Windows[0]
		if w.Holds == nil || w.Holds.PrevAt == nil || w.Holds.Tokens != 100000 || w.HoldsWhy != "" {
			t.Fatalf("used %v after the reset: holds %+v why %q, want the last window's 100000 tokens, marked", used, w.Holds, w.HoldsWhy)
		}
	}

	// a restart: what is kept is on disk
	carry.Lock()
	carry.m = nil
	carry.Unlock()
	w := WithWindowHolds(card(later, 0, week-time.Hour), later)[0].Windows[0]
	if w.Holds == nil || w.Holds.PrevAt == nil || w.Holds.Tokens != 100000 {
		t.Fatalf("after a restart: %+v", w.Holds)
	}

	// the same window, nothing yet told: not another window's
	other := WithWindowHolds(card(now, 1, 5*24*time.Hour), now)[0].Windows[0]
	if other.Holds != nil || other.HoldsWhy != provider.HoldsLow {
		t.Fatalf("same window under the floor: %+v %q, want none and low", other.Holds, other.HoldsWhy)
	}

	// another account has none to carry
	q := card(later, 0, week-time.Hour)
	q[0].User = "other@example.com"
	if o := WithWindowHolds(q, later)[0].Windows[0]; o.Holds != nil {
		t.Fatalf("another account got %+v", o.Holds)
	}

	// the new window tells its own once it can
	r := kimi
	r.Time, r.Model, r.Input, r.Output = later.Add(-30*time.Minute), "claude-sonnet-4-6", 5000, 5000
	Append(r)
	own := WithWindowHolds(card(later, 10, week-time.Hour), later)[0].Windows[0]
	if own.Holds == nil || own.Holds.PrevAt != nil || own.Holds.Tokens != 100000 {
		t.Fatalf("new window with data: %+v", own.Holds)
	}
}

// Norethcy on X: Kiro Pro's month, 991.86 of 1,000 credits used, told a
// whole of about 78M tokens; once the 1,000 were used up and the calls went
// on on a re:Invent bonus, the month said "not enough data" (credits). It
// keeps the last whole told while the month had some left, with when it
// was reckoned, until the month starts again: never one counting a call
// the bonus may have paid for, and across a restart. The card is what the
// Kiro plugin reports (readUsage): the month's credits with a 30-day span,
// set credits once used up with a bonus left, and the bonus aside.
func TestWholeKeptWhileTheWindowRunsOnCredits(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	reset := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) // the month began 11-20
	kiro := Record{Agent: "claude-code", Provider: "kiro", ProviderAccount: "noreth@example.com", Status: 200, Model: "claude-sonnet-4-6"}
	call := func(at time.Time, in, out int) {
		r := kiro
		r.Time, r.Input, r.Output = at, in, out
		Append(r)
	}
	call(now.Add(-20*24*time.Hour), 1, 1) // the log's first call, before the month
	call(now.Add(-5*24*time.Hour), 600000, 174050)
	bonusRuns := reset.Add(30 * 24 * time.Hour)
	card := func(at time.Time, used float64, onBonus bool, end time.Time) []provider.SubscriptionQuota {
		a := at
		amount := used * 10
		return []provider.SubscriptionQuota{{Provider: "kiro", User: "noreth@example.com", Plan: "Kiro Pro", ReadAt: &a, Windows: []provider.QuotaWindow{
			{Name: "Credits", Used: used, Amount: amount, Limit: 1000, Unit: "credits", ResetsAt: &end, Span: 30 * 24 * time.Hour, Credits: onBonus},
			{Name: "re:Invent bonus", Used: 12, Amount: 60, Limit: 500, Unit: "credits", RunsOutAt: &bonusRuns, Aside: true},
		}}}
	}
	const whole = 780402 // 774,050 routed over 99.186%
	told := WithWindowHolds(card(now, 99.186, false, reset), now)[0].Windows[0]
	if told.Holds == nil || told.Holds.Tokens != whole || told.Holds.AsOf != nil {
		t.Fatalf("with some left: %+v (%q), want %d tokens, not kept", told.Holds, told.HoldsWhy, whole)
	}

	// the 1,000 used up; a call answered since was paid from the bonus
	later := now.Add(3 * time.Hour)
	call(now.Add(time.Hour), 400000, 100000)
	w := WithWindowHolds(card(later, 100, true, reset), later)[0].Windows[0]
	if w.Holds == nil || w.HoldsWhy != "" || w.Holds.Tokens != whole || w.Holds.AsOf == nil || !w.Holds.AsOf.Equal(now) || w.Holds.PrevAt != nil {
		t.Fatalf("on the bonus: holds %+v why %q, want the last whole with some left (%d), as of %v", w.Holds, w.HoldsWhy, whole, now)
	}

	// a restart: what is kept is on disk
	carry.Lock()
	carry.m = nil
	carry.Unlock()
	if w := WithWindowHolds(card(later, 100, true, reset), later)[0].Windows[0]; w.Holds == nil || w.Holds.Tokens != whole || w.Holds.AsOf == nil {
		t.Fatalf("after a restart: %+v (%q)", w.Holds, w.HoldsWhy)
	}

	// another account of the same provider has none to keep
	q := card(later, 100, true, reset)
	q[0].User = "other@example.com"
	if o := WithWindowHolds(q, later)[0].Windows[0]; o.Holds != nil {
		t.Fatalf("another account got %+v", o.Holds)
	}

	// the next month on the bonus again from its start: not the last
	// month's figure as this month's
	next := reset.Add(time.Hour)
	nextEnd := reset.AddDate(0, 1, 0)
	call(reset.Add(30*time.Minute), 1000, 1000)
	if n := WithWindowHolds(card(next, 100, true, nextEnd), next)[0].Windows[0]; n.Holds != nil && n.Holds.AsOf != nil {
		t.Fatalf("a new month on the bonus got the last month's figure: %+v", n.Holds)
	}

	// a kept file that doesn't parse is no figure, not a made-up one
	if err := os.WriteFile(carryPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	carry.Lock()
	carry.m = nil
	carry.Unlock()
	if w := WithWindowHolds(card(later, 100, true, reset), later)[0].Windows[0]; w.Holds != nil || w.HoldsWhy != provider.HoldsCredits {
		t.Fatalf("an unreadable kept file: %+v (%q), want none and credits", w.Holds, w.HoldsWhy)
	}
}

// By the first reading of none the bonus may already have paid for calls
// since the last reading of some (Norethcy): a whole told at 100% on a
// window the account goes on past (Credits) may mix the two, so the last
// one told with some left is shown, and the mixed one isn't kept as it.
// A window that stops the account at 100% keeps its own figure.
func TestWholeAtFullOnCreditsIsTheLastWithSomeLeft(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	end := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	since := end.AddDate(0, -1, 0)
	card := func(used float64, onCredits bool, tokens int64) []provider.SubscriptionQuota {
		return []provider.SubscriptionQuota{{Provider: "kiro", User: "u@example.com", Windows: []provider.QuotaWindow{
			{Name: "Credits", Used: used, ResetsAt: &end, Span: 30 * 24 * time.Hour, Credits: onCredits,
				Holds: &provider.WindowHolds{Tokens: tokens, Used: used, Since: since}},
		}}}
	}
	carryHolds(card(80, false, 1000000), now)
	later := now.Add(time.Hour)
	got := carryHolds(card(100, true, 1300000), later)[0].Windows[0]
	if got.Holds == nil || got.Holds.Tokens != 1000000 || got.Holds.AsOf == nil || !got.Holds.AsOf.Equal(now) {
		t.Fatalf("told at 100%% past the window: %+v, want the 1000000 told with some left, as of %v", got.Holds, now)
	}
	// and the next reading with some left can't happen in the window; one
	// at 100% that stops the account is its own
	if got := carryHolds(card(100, false, 1300000), later)[0].Windows[0]; got.Holds == nil || got.Holds.Tokens != 1300000 || got.Holds.AsOf != nil {
		t.Fatalf("a window that stops at 100%%: %+v, want its own 1300000", got.Holds)
	}
}
