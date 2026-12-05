package usage

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// spendSeries is readings an hour apart from start, left as given, and
// for each stretch between two of them a call of magpie's costing that
// much (none for 0), 100k tokens each, in the stretch's middle.
func spendSeries(start time.Time, left []float64, spent []float64) ([]provider.QuotaPoint, []spendCall) {
	reset := start.Add(30 * 24 * time.Hour)
	var pts []provider.QuotaPoint
	for i, l := range left {
		pts = append(pts, provider.QuotaPoint{At: start.Add(time.Duration(i) * time.Hour), Left: l, ResetsAt: &reset})
	}
	var calls []spendCall
	for i, c := range spent {
		if c > 0 {
			calls = append(calls, spendCall{at: start.Add(time.Duration(i)*time.Hour + 30*time.Minute), cost: c, tokens: 100000, priced: true})
		}
	}
	return pts, calls
}

// chen on Discord, Doc 2's worked examples: OpenCode's plan, whose share
// fell 2 points once with no call of magpie's (use outside magpie, left
// out), holds 20; Command Code's, run to its end by magpie alone, 16.
func TestReckonSpendChensExamples(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	first := start.Add(-time.Hour)

	pts, calls := spendSeries(start, []float64{100, 90, 80, 78, 68, 58, 50}, []float64{2, 2, 0, 2, 2, 1.6})
	got, why := reckonSpend(pts, calls, first)
	if why != "" || got == nil {
		t.Fatalf("OpenCode A: none, %q", why)
	}
	if !near(got.Cost, 20) || !near(got.Used, 48) || !near(got.Outside, 2) || got.Readings != 7 || got.Calls != 5 || got.Sure != "high" || got.R2 != 1 {
		t.Errorf("OpenCode A: %+v, want 20 from 48 points, 2 outside, high", got)
	}
	// 9.6 over 500k tokens
	if !near(got.PerM, 19.2) {
		t.Errorf("OpenCode A: %v a million tokens, want 19.2", got.PerM)
	}
	if !got.Since.Equal(start) {
		t.Errorf("OpenCode A since %v", got.Since)
	}

	pts, calls = spendSeries(start, []float64{100, 80, 60, 40, 20, 0}, []float64{3.2, 3.2, 3.2, 3.2, 3.2})
	got, why = reckonSpend(pts, calls, first)
	if why != "" || got == nil || !near(got.Cost, 16) || got.Sure != "measured" || got.Outside != 0 {
		t.Errorf("Command Code B-1: %+v %q, want 16 measured", got, why)
	}
}

// A reading late to follow the spend: what was spent while the share
// stood still goes with the next fall, not as use outside magpie.
func TestReckonSpendCarriesALateReading(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pts, calls := spendSeries(start, []float64{100, 100, 90, 80, 70, 60}, []float64{2, 0, 2, 2, 2})
	got, why := reckonSpend(pts, calls, start.Add(-time.Hour))
	if why != "" || got == nil || !near(got.Cost, 20) || got.Outside != 0 || got.Calls != 4 {
		t.Fatalf("%+v %q, want 20 with nothing outside", got, why)
	}
}

// Where the readings don't bear it out there is no whole, and why.
func TestReckonSpendSaysWhyNot(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	first := start.Add(-time.Hour)
	for name, c := range map[string]struct {
		left, spent []float64
		first       time.Time
		unpriced    bool
		want        string
	}{
		"four readings":              {left: []float64{100, 90, 80, 70}, spent: []float64{2, 2, 2}, want: provider.SpendFew},
		"four points moved":          {left: []float64{100, 99, 98, 97, 96}, spent: []float64{1, 1, 1, 1}, want: provider.SpendStill},
		"a third outside magpie":     {left: []float64{100, 90, 80, 70, 55}, spent: []float64{2, 2, 2, 0}, want: provider.SpendOutside},
		"spend not followed":         {left: []float64{100, 90, 80, 70, 60}, spent: []float64{1, 1, 1, 10}, want: provider.SpendUnsteady},
		"two stretches met":          {left: []float64{100, 80, 60, 59.5, 59.2, 59}, spent: []float64{4, 4, 0, 0, 0}, want: provider.SpendFew},
		"nothing of magpie's":        {left: []float64{100, 90, 80, 70, 60}, spent: []float64{0, 0, 0, 0}, want: provider.HoldsNoneRouted},
		"a call with no price":       {left: []float64{100, 90, 80, 70, 60}, spent: []float64{2, 2, 2, 2}, unpriced: true, want: provider.SpendUnpriced},
		"readings before the log":    {left: []float64{100, 90, 80, 70, 60}, spent: []float64{2, 2, 2, 2}, first: start.Add(90 * time.Minute), want: provider.SpendFew},
		"the log has no call at all": {left: []float64{100, 90, 80, 70, 60}, spent: []float64{2, 2, 2, 2}, first: time.Time{}, want: provider.HoldsNoneRouted},
	} {
		pts, calls := spendSeries(start, c.left, c.spent)
		if c.unpriced {
			calls[1].priced = false
		}
		f := c.first
		if f.IsZero() && name != "the log has no call at all" {
			f = first
		}
		if got, why := reckonSpend(pts, calls, f); got != nil || why != c.want {
			t.Errorf("%s: %+v %q, want %q", name, got, why, c.want)
		}
	}
}

// A window of a few hours rolls: its share comes back as it goes, and
// isn't reckoned however many readings it has.
func TestSpendSkipsAShortWindow(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	qs := []provider.SubscriptionQuota{{Provider: "opencode", Windows: []provider.QuotaWindow{{Name: "5 hours", Used: 40, ResetsAt: &reset, Span: 5 * time.Hour}}}}
	p := planSpends(qs, now, now.Add(-time.Hour), func(string) []provider.QuotaHistory { return nil })
	out := p.apply(qs, now.Add(-time.Hour))
	if w := out[0].Windows[0]; w.Spend != nil || w.SpendWhy != provider.SpendShort {
		t.Fatalf("%+v", w)
	}
	if qs[0].Windows[0].SpendWhy != "" {
		t.Fatal("the caller's windows were written")
	}
}

// chen on Discord: an OpenCode plan's card, the provider's one key, names
// no account, and its calls, on that key, none either, so its Tokens row
// said "not reckoned yet" for good. Its whole is now the spend through
// it over its share's fall, from the readings kept since it started.
func TestWithWindowHoldsTellsASoleKeysSpend(t *testing.T) {
	holdsHome(t)
	now := holdClock(t, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	reset := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	start := now.Add(-7 * time.Hour)
	left := []float64{100, 90, 80, 78, 68, 58, 50}
	spent := []float64{2, 2, 0, 2, 2, 1.6}
	var pts []provider.QuotaPoint
	for i, l := range left {
		pts = append(pts, provider.QuotaPoint{At: start.Add(time.Duration(i) * time.Hour), Left: l, ResetsAt: &reset})
	}
	b, _ := json.Marshal(map[string]map[string][]provider.QuotaPoint{"opencode|": {"Monthly": pts}})
	if err := provider.MergeQuotaHistory(b, now); err != nil {
		t.Fatal(err)
	}
	// claude-opus-4-7 at 25 a million out: 80k out is 2
	Append(Record{Time: start.Add(-48 * time.Hour), Provider: "opencode", Model: "claude-opus-4-7", Output: 10, Status: 200})
	for i, c := range spent {
		if c > 0 {
			Append(Record{Time: start.Add(time.Duration(i)*time.Hour + 30*time.Minute), Provider: "opencode", ProviderKeyName: "main", Model: "claude-opus-4-7", Output: int(math.Round(c / 25 * 1e6)), Status: 200})
		}
	}
	readAt := start.Add(6 * time.Hour)
	cards := []provider.SubscriptionQuota{{Provider: "opencode", ReadAt: &readAt, Windows: []provider.QuotaWindow{{Name: "Monthly", Used: 50, ResetsAt: &reset, Span: 30 * 24 * time.Hour}}}}
	got := WithWindowHolds(cards, now)
	w := got[0].Windows[0]
	if w.Spend == nil || w.SpendWhy != "" {
		t.Fatalf("no spend: %q %+v", w.SpendWhy, w)
	}
	if !near(w.Spend.Cost, 20) || w.Spend.Calls != 5 || !near(w.Spend.Outside, 2) || w.Spend.Sure != "high" {
		t.Errorf("%+v, want 20 from 5 calls, 2 points outside magpie", w.Spend)
	}
	// it goes out as the card's "spend" (the Routing page reads it there)
	j, _ := json.Marshal(provider.QuotaSpan{Spend: w.Spend})
	var m map[string]any
	json.Unmarshal(j, &m)
	if s, _ := m["spend"].(map[string]any); s == nil || s["cost"] != 20.0 {
		t.Errorf("as JSON: %s", j)
	}
	if cards[0].Windows[0].Spend != nil {
		t.Error("the caller's card was written")
	}

	// Two cards of the provider, one without a user: whose calls are
	// whose isn't known, so neither tries.
	two := append(cards, provider.SubscriptionQuota{Provider: "opencode", User: "other", ReadAt: &readAt, Windows: []provider.QuotaWindow{{Name: "Monthly", Used: 10, ResetsAt: &reset, Span: 30 * 24 * time.Hour}}})
	if w := WithWindowHolds(two, now)[0].Windows[0]; w.Spend != nil || w.SpendWhy != "" {
		t.Errorf("with a second card: %+v", w)
	}
}
