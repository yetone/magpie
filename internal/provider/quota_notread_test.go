package provider

import (
	"testing"
	"time"
)

// shrekcg (plugins#1923): agy-cli's background reads were held for an
// hour and a half, and the card stood in for them with the last good
// reading, its 5 hours at 56% used. Once that window's reset passed the
// card said "100% left", while the account was at 97% left: nothing had
// read it since. A kept window whose reset came after its reading says
// it hasn't been read since (NotReadSince), and routing still takes it
// as started again, as it did.
func TestKeptWindowResetSinceItsReadingIsNotFull(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	restart := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	restart()
	defer restart()

	// every clock the path reads is time.Now(): the reading's time and
	// the resets are set against it, an hour and more apart
	now := time.Now()
	readAt := now.Add(-90 * time.Minute)
	fiveReset := now.Add(-30 * time.Minute) // after the reading, before now
	stale := now.Add(-2 * time.Hour)        // passed before the reading
	week := now.Add(72 * time.Hour)
	lastQuotas.Lock()
	lastQuotas.loaded = true
	lastQuotas.m = map[string]lastQuota{"agy-plugin/a@x.com": {At: readAt, Q: SubscriptionQuota{
		Provider: "agy-plugin", Name: "Antigravity", User: "a@x.com", Windows: []QuotaWindow{
			{Name: "5 hours", Used: 56, ResetsAt: &fiveReset},
			{Name: "Weekly", Used: 30, ResetsAt: &week},
			{Name: "Daily", Used: 80, ResetsAt: &stale},
		}}}}
	lastQuotas.Unlock()

	q := keepLast(SubscriptionQuota{Provider: "agy-plugin", User: "a@x.com", Error: "agy-cli's allowance is due to be renewed"}, "")
	if q.AsOf == nil || !q.AsOf.Equal(readAt) || len(q.Windows) != 3 {
		t.Fatalf("not kept: %+v", q)
	}
	five, weekly, daily := q.Windows[0], q.Windows[1], q.Windows[2]
	if five.NotReadSince == nil || !five.NotReadSince.Equal(fiveReset) {
		t.Errorf("5 hours reset since its reading isn't said unread: %+v", five)
	}
	// routing goes by it as before: started again, not held
	if five.Used != 0 || five.ResetsAt != nil {
		t.Errorf("5 hours isn't started again for routing: %+v", five)
	}
	if weekly.NotReadSince != nil || weekly.Used != 30 || weekly.ResetsAt == nil {
		t.Errorf("weekly, not reset yet, changed: %+v", weekly)
	}
	// a reset that had passed by the reading is the reading's (a late
	// /usage), started again with nothing to say
	if daily.NotReadSince != nil || daily.Used != 0 {
		t.Errorf("daily, reset before its reading: %+v", daily)
	}
	// the weekly's 30 is the most used; the 5 hours's 56 is gone
	if used, _ := allowanceOf(q.Windows, now).For("gemini-3-pro", now); used != 30 {
		t.Errorf("routing reads %v used, want 30", used)
	}

	// what the API and `magpie quota --json` say of it
	if r := quotaReport([]SubscriptionQuota{q}, nil, nil, now); len(r) != 1 || len(r[0].Windows) != 3 || r[0].Windows[0].NotReadSince == nil || !r[0].Windows[0].NotReadSince.Equal(fiveReset) {
		t.Errorf("QuotaSpan drops NotReadSince: %+v", r)
	}
	// and no point is drawn for it in the history
	if _, ok := pointOf(five, readAt, now); ok {
		t.Error("an unread window is drawn in the history")
	}
}

// A Claude account's kept /usage reading (claudeUsageEntry.windows) is
// marked the same way; a fresh /usage read whose reset lags the clock
// is not.
func TestElapsedMarksOnlyResetsSinceTheRead(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	reset := now.Add(-10 * time.Minute)
	ws := []QuotaWindow{{Name: "5 hours", Used: 70, ResetsAt: &reset}}
	if got := elapsed(ws, now.Add(-time.Hour), now)[0]; got.NotReadSince == nil || !got.NotReadSince.Equal(reset) || got.Used != 0 || got.ResetsAt != nil {
		t.Errorf("read before the reset: %+v", got)
	}
	if got := elapsed(ws, now, now)[0]; got.NotReadSince != nil || got.Used != 0 {
		t.Errorf("read after the reset: %+v", got)
	}
	if got := elapsed(ws, time.Time{}, now)[0]; got.NotReadSince == nil {
		t.Errorf("no read time: %+v", got)
	}
	if got := elapsed(ws, now.Add(-time.Hour), reset.Add(-time.Second))[0]; got.NotReadSince != nil || got.Used != 70 {
		t.Errorf("before the reset: %+v", got)
	}
	if ws[0].Used != 70 || ws[0].NotReadSince != nil {
		t.Errorf("elapsed changed its input: %+v", ws[0])
	}
	e := claudeUsageEntry{at: now.Add(-time.Hour), ws: ws}
	if got := e.windows(now)[0]; got.NotReadSince == nil {
		t.Errorf("kept Claude window: %+v", got)
	}
}
