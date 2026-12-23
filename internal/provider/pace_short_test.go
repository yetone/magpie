package provider

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

// Use before expiry weighs the five hours beside the week (xianhongtao on
// Discord): what of its week an account can spend before its five hours
// renew is at most what they have left, as a share of the week, so its
// pace is the less of its week's and that. A, its week 60% left over
// 100h (0.6 an hour) but its five hours 12% left for 4.5h (12 / 7 /
// 4.5h ≈ 0.38), goes after B, its week 50% left over 100h (0.5) and its
// five hours fresh. Before, A went first on its week alone and was sent
// into its five-hour cap.
func TestPaceWeighsTheFiveHours(t *testing.T) {
	now := time.Now()
	five, week := 5*time.Hour, 7*24*time.Hour
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	a := Allowance{
		{Name: "5 hours", Used: 88, Resets: now.Add(4*time.Hour + 30*time.Minute), Span: five},
		{Name: "Week", Used: 40, Resets: now.Add(100 * time.Hour), Span: week},
	}
	b := Allowance{
		{Name: "5 hours", Used: 0, Span: five},
		{Name: "Week", Used: 50, Resets: now.Add(100 * time.Hour), Span: week},
	}
	pa, dueA := a.Pace("gpt-5.6-sol", now)
	pb, dueB := b.Pace("gpt-5.6-sol", now)
	if !near(pa, 12/7.0/4.5) || !dueA.Equal(now.Add(4*time.Hour+30*time.Minute)) {
		t.Fatalf("A: pace %v due %v, want %v at its five hours' reset", pa, dueA, 12/7.0/4.5)
	}
	if !near(pb, 0.5) || !dueB.Equal(now.Add(100*time.Hour)) {
		t.Fatalf("B: pace %v due %v, want its week's 0.5", pb, dueB)
	}
	if pa >= pb {
		t.Fatalf("A, near the end of its five hours, goes first: %v >= %v", pa, pb)
	}
	if left, ok := a.PaceShort("gpt-5.6-sol", now); !ok || !near(left, 12) {
		t.Fatalf("A went by its five hours, 12 left: %v %v", left, ok)
	}
	if _, ok := b.PaceShort("gpt-5.6-sol", now); ok {
		t.Fatal("B went by its week")
	}

	// the five hours alone (Claude Enterprise) go as before (#576)
	alone := Allowance{{Used: 20, Resets: now.Add(2 * time.Hour), Span: five}}
	if p, _ := alone.Pace("m", now); !near(p, 40) {
		t.Fatalf("five hours alone: %v", p)
	}
	if _, ok := alone.PaceShort("m", now); ok {
		t.Fatal("five hours alone are not beside a week")
	}
	// a week with no short window, as before
	if p, _ := (Allowance{{Used: 40, Resets: now.Add(100 * time.Hour), Span: week}}).Pace("m", now); !near(p, 0.6) {
		t.Fatalf("week alone: %v", p)
	}
	// a cap of minutes is a rate cap, not an allowance
	rpm := Allowance{{Used: 99, Resets: now.Add(time.Minute), Span: time.Minute}, {Used: 40, Resets: now.Add(100 * time.Hour), Span: week}}
	if p, _ := rpm.Pace("m", now); !near(p, 0.6) {
		t.Fatalf("a minute's cap counted: %v", p)
	}
}

// ShortRatio: the vendor's own counts in one unit, else the wholes magpie
// reckoned from its calls (cost when both are priced, else tokens), else
// 1:7 for five hours in a week, scaled to the spans. A ratio under one or
// over the short windows the week could hold isn't believed.
func TestShortRatio(t *testing.T) {
	five, week := 5*time.Hour, 7*24*time.Hour
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	w, s := Limit{Span: week}, Limit{Span: five}
	if r := ShortRatio(w, s); !near(r, 7) {
		t.Fatalf("assumed: %v", r)
	}
	if r := ShortRatio(Limit{Span: 30 * 24 * time.Hour}, Limit{Span: time.Hour}); !near(r, 7*30/7.0*5) {
		t.Fatalf("a month over an hour, scaled: %v", r)
	}
	if r := ShortRatio(Limit{}, s); !near(r, 7) {
		t.Fatalf("a budget window of no told span is a week: %v", r)
	}
	told := func(wOf, sOf float64, wu, su string) float64 {
		return ShortRatio(Limit{Span: week, Of: wOf, Unit: wu}, Limit{Span: five, Of: sOf, Unit: su})
	}
	if r := told(1500, 100, "requests", "requests"); !near(r, 15) {
		t.Fatalf("told: %v", r)
	}
	if r := told(1500, 100, "credits", "requests"); !near(r, 7) {
		t.Fatalf("told in two units: %v", r)
	}
	if r := told(50, 100, "requests", "requests"); !near(r, 7) {
		t.Fatalf("told under one: %v", r)
	}
	if r := told(5000, 100, "requests", "requests"); !near(r, 7) {
		t.Fatalf("told over 33.6 five hours a week: %v", r)
	}
	holds := func(cost float64, tokens int64, priced bool) *WindowHolds {
		return &WindowHolds{Cost: cost, Tokens: tokens, Priced: priced}
	}
	w.whole, s.whole = holds(600, 10_000_000, true), holds(50, 2_000_000, true)
	if r := ShortRatio(w, s); !near(r, 12) {
		t.Fatalf("measured by cost: %v", r)
	}
	w.whole.BaseCost, s.whole.BaseCost = 400, 40
	if r := ShortRatio(w, s); !near(r, 10) {
		t.Fatalf("measured by base cost: %v", r)
	}
	s.whole.Priced = false
	if r := ShortRatio(w, s); !near(r, 5) {
		t.Fatalf("measured by tokens: %v", r)
	}
	w.Of, s.Of, w.Unit, s.Unit = 900, 100, "requests", "requests"
	if r := ShortRatio(w, s); !near(r, 9) {
		t.Fatalf("told before measured: %v", r)
	}
}

// routing takes a window's whole from the reading, else the one kept
// across its reset (KeptWhole), so a measured ratio decides the pace.
func TestRoutedAllowanceKeepsWholes(t *testing.T) {
	now := time.Now()
	old := KeptWhole
	t.Cleanup(func() { KeptWhole = old })
	var asked []string
	KeptWhole = func(card, user, line string) *WindowHolds {
		asked = append(asked, card+"/"+user+"/"+line)
		if line == "5 hours" {
			return &WindowHolds{Tokens: 1_000_000}
		}
		return nil
	}
	ws := []QuotaWindow{
		{Name: "5 hours", Used: 88, ResetsAt: ptr(now.Add(4*time.Hour + 30*time.Minute)), Span: 5 * time.Hour},
		{Name: "Week", Used: 40, ResetsAt: ptr(now.Add(100 * time.Hour)), Span: 7 * 24 * time.Hour, Holds: &WindowHolds{Tokens: 20_000_000}},
	}
	q := SubscriptionQuota{Provider: "ChatGPT", User: "a@x.com", Windows: ws}
	a, ok := routedAllowance("codex", "a@x.com", q, now)
	if !ok {
		t.Fatal("no allowance")
	}
	if q.Windows[0].Holds != nil {
		t.Fatal("the reading was written to")
	}
	if len(asked) != 1 || asked[0] != "ChatGPT/a@x.com/5 hours" {
		t.Fatalf("asked %v", asked)
	}
	// 20:1 measured: 12 / 20 / 4.5h
	if p, _ := a.Pace("gpt-5.6-sol", now); math.Abs(p-12/20.0/4.5) > 1e-9 {
		t.Fatalf("pace %v, want the measured 1:20's %v", p, 12/20.0/4.5)
	}
}

// OpenCode Go tells percents only, and its docs what each window is of the
// month: the five hours 20%, the week 50%. ShortRatio goes by that, from a
// fresh reading, from one kept over a restart and from another magpie's
// card, and only where both windows have it: counts told in one unit come
// first, and a vendor with neither keeps the ratio it had.
func TestShortRatioByGosDocs(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	_, ws, err := readOpenCodeGo([]byte(`{"usage":{
		"rolling":{"status":"ok","percent":50,"resetsAt":"2026-12-02T02:00:00.000Z"},
		"weekly":{"status":"ok","percent":10,"resetsAt":"2026-12-05T00:00:00.000Z"},
		"monthly":{"status":"ok","percent":40,"resetsAt":"2026-12-04T00:00:00.000Z"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	check := func(from string, a Allowance) {
		t.Helper()
		if len(a) != 3 {
			t.Fatalf("%s: %d windows", from, len(a))
		}
		if m, w := ShortRatio(a[2], a[0]), ShortRatio(a[1], a[0]); !near(m, 5) || !near(w, 2.5) {
			t.Errorf("%s: a month holds %v five-hours and a week %v, want 5 and 2.5", from, m, w)
		}
	}
	check("fresh", allowanceOf(ws, now))

	card := SubscriptionQuota{Provider: "opencode-go", Name: "OpenCode Go", User: "k", Kind: "subscription", Windows: ws}
	b, err := json.Marshal(ToldRouting([]SubscriptionQuota{card}))
	if err != nil {
		t.Fatal(err)
	}
	var peer []SubscriptionQuota
	if err := json.Unmarshal(b, &peer); err != nil {
		t.Fatal(err)
	}
	if got := withRouting(peer); len(got) != 1 {
		t.Fatalf("another magpie's card: %d", len(got))
	} else {
		check("another magpie's card", allowanceOf(got[0].Windows, now))
	}

	isolate(t)
	forget := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	forget()
	t.Cleanup(forget)
	keepLast(card, "k")
	forget() // magpie started again: read from disk
	lastQuotas.Lock()
	lastQuotas.load()
	kept, ok := lastQuotas.reported("opencode-go/k")
	lastQuotas.Unlock()
	if !ok {
		t.Fatal("the card wasn't kept")
	}
	check("kept over a restart", allowanceOf(kept.Windows, now))

	told := Limit{Span: 7 * 24 * time.Hour, part: .5, Of: 900, Unit: "requests"}
	if r := ShortRatio(told, Limit{Span: 5 * time.Hour, part: .2, Of: 100, Unit: "requests"}); !near(r, 9) {
		t.Errorf("counts told in one unit: %v, want 9", r)
	}
	if r := ShortRatio(told, Limit{Span: 5 * time.Hour}); !near(r, 7) {
		t.Errorf("only one window's share told: %v, want 7", r)
	}
	kimi := Allowance{{Span: 7 * 24 * time.Hour}, {Span: 5 * time.Hour}}
	if r := ShortRatio(kimi[0], kimi[1]); !near(r, 7) {
		t.Errorf("a vendor that tells neither: %v, want 7", r)
	}
}
