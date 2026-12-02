package usage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// fakeOutside stands in for the plugin host: one plugin that lists its
// calls (Cursor's, as auth.calls gives them) with one account, and the
// since each reading asked from.
func fakeOutside(t *testing.T, now time.Time, calls func(since time.Time) ([]plugin.OutsideCall, error)) *[]time.Time {
	t.Helper()
	was := outsideIO
	t.Cleanup(func() { outsideIO = was })
	var asked []time.Time
	outsideIO.providers = func() []plugin.Provider {
		return []plugin.Provider{
			{ID: "cursor", Calls: true, Accounts: []plugin.Account{{Key: "cursor"}}},
			{ID: "other", Accounts: []plugin.Account{{Key: "other"}}},
		}
	}
	outsideIO.calls = func(_ context.Context, id, account string, since time.Time) ([]plugin.OutsideCall, error) {
		if id != "cursor" || account != "cursor" {
			t.Fatalf("asked %s/%s, which doesn't list its calls", id, account)
		}
		asked = append(asked, since)
		return calls(since)
	}
	outsideIO.now = func() time.Time { return now }
	return &asked
}

// Calls a plugin says were made outside magpie (Cursor's editor and
// cursor-agent, WaiooT on X) are counted on the Usage page as reported
// calls: by the plugin's agent and provider, tokens and the vendor's cost
// as given, each once however often it is read again.
func TestOutsideCallsCounted(t *testing.T) {
	settleHome(t)
	forgetOutside()
	t.Cleanup(forgetOutside)
	now := time.Now().Truncate(time.Second)
	cost := 0.00415
	ev := []plugin.OutsideCall{
		{RID: "ev-1", T: now.Add(-2 * time.Hour).UnixMilli(), Model: "grok-4.7-medium", In: 1200, Out: 300, CacheRead: 45000, Cost: &cost, Session: "conv-1"},
		{RID: "ev-2", T: now.Add(-time.Hour).UnixMilli(), Model: "claude-haiku-5-5-thinking-high", In: 2, Out: 7, CacheWrite: 2052},
	}
	asked := fakeOutside(t, now, func(time.Time) ([]plugin.OutsideCall, error) { return ev, nil })
	clock := now
	outsideIO.now = func() time.Time { return clock }
	ReadOutsideCalls(context.Background()) // read, not yet written
	if rows, _, _ := Ledger(All, Filter{Through: SourceReported}); len(rows) != 0 {
		t.Fatalf("written at their first reading: %+v", rows)
	}
	clock = now.Add(outsideEvery)
	ReadOutsideCalls(context.Background()) // as they were: written
	forgetReported()                       // a restart reads them once more
	forgetOutside()
	clock = now.Add(2 * outsideEvery)
	ReadOutsideCalls(context.Background())

	rows, _, _ := Ledger(All, Filter{Through: SourceReported})
	if len(rows) != 2 {
		t.Fatalf("%d reported rows, want 2: %+v", len(rows), rows)
	}
	recs := Load(time.Time{})
	var got []Record
	for _, r := range recs {
		if r.Source == SourceReported {
			got = append(got, r)
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d reported records in the log, want 2", len(got))
	}
	r := got[0]
	if r.Agent != "cursor" || r.Provider != "cursor" || r.Model != "grok-4.7-medium" || r.Input != 1200 || r.Output != 300 || r.CacheRead != 45000 ||
		r.RequestID != "cursor:ev-1" || r.Session != "conv-1" || r.OwnCost == nil || *r.OwnCost != cost || !r.Time.Equal(now.Add(-2*time.Hour)) || r.Status != 200 {
		t.Fatalf("first row %+v", r)
	}
	if got[1].CacheWrite != 2052 || got[1].OwnCost != nil {
		t.Fatalf("second row %+v", got[1])
	}
	// the first reading went 30 days back; the next from the oldest call
	// it left pending, then from a little before the last one ended
	if len(*asked) != 3 || !(*asked)[0].Equal(now.Add(-outsideBack)) || !(*asked)[1].Equal(now.Add(-2*time.Hour)) || !(*asked)[2].Equal(now.Add(outsideEvery-outsideOverlap)) {
		t.Fatalf("asked from %v", *asked)
	}
}

// forgetOutside is a restart, as far as the calls pending go.
func forgetOutside() {
	outsideMu.Lock()
	outsidePending = map[string]map[string]pendingCall{}
	outsideMu.Unlock()
}

// The first reading starts after the gateway's last call to the plugin's
// provider: those were sent before the plugin knew its own, and are in the
// log already. A reading that fails asks again from the same time.
func TestOutsideCallsStartAfterTheGateway(t *testing.T) {
	settleHome(t)
	forgetOutside()
	t.Cleanup(forgetOutside)
	now := time.Now().Truncate(time.Second)
	through := now.Add(-8 * time.Hour)
	Append(Record{Time: through, Agent: "claude", Provider: "cursor", Model: "auto", Input: 10, Output: 1, Status: 200, RequestID: "gw-1"})
	Append(Record{Time: now.Add(-time.Hour), Agent: "claude", Provider: "claude", Model: "x", Status: 200, RequestID: "gw-2"})
	fail := true
	asked := fakeOutside(t, now, func(time.Time) ([]plugin.OutsideCall, error) {
		if fail {
			return nil, errors.New("503")
		}
		// the plugin lists from 30 days back; the gateway sent the one
		// before its last call (old enough to be written at once)
		return []plugin.OutsideCall{
			{RID: "ev-sent", T: through.Add(-time.Minute).UnixMilli(), Model: "auto", In: 10},
			{RID: "ev-after", T: through.Add(2 * time.Minute).UnixMilli(), Model: "auto", In: 10},
		}, nil
	})
	ReadOutsideCalls(context.Background())
	fail = false
	ReadOutsideCalls(context.Background())
	ReadOutsideCalls(context.Background())
	// the first goes 30 days back for the plugin's own calls alone
	// (TestOutsideCallsSettled), and asks again from there when it failed
	back := now.Add(-outsideBack)
	if len(*asked) != 3 || !(*asked)[0].Equal(back) || !(*asked)[1].Equal(back) || !(*asked)[2].Equal(now.Add(-outsideOverlap)) {
		t.Fatalf("asked from %v, want %v twice, then %v", *asked, back, now.Add(-outsideOverlap))
	}
	if rows, _, _ := Ledger(All, Filter{Through: SourceReported}); len(rows) != 1 || rows[0].RequestID != "cursor:ev-after" {
		t.Fatalf("reported %+v, want ev-after alone", rows)
	}
}

// A call Cursor lists while it runs grows (fivvvvvv, plugins#1835: one
// read at $0.056644 ended at $1.186330): it is written once it is an hour
// old and a reading 5 minutes on finds it as it was, or as it is once it
// is 6 hours old. A call the plugin made for magpie (own) is never
// written, and is noted as served here, back 30 days on the first reading
// and from the gateway's last call on not; a call another computer's
// gateway served is never written either; and a call from before the
// first reading's start is still left out.
func TestOutsideCallsSettled(t *testing.T) {
	settleHome(t)
	forgetOutside()
	t.Cleanup(forgetOutside)
	now := time.Now().Truncate(time.Second)
	through := now.Add(-2 * 24 * time.Hour)
	Append(Record{Time: through, Agent: "claude", Provider: "cursor", Model: "auto", Input: 10, Output: 1, Status: 200, RequestID: "gw-1"})
	if err := KeepShared(SharedDay{Computer: "bbbb0000bbbb0000", Day: now.Add(-time.Hour).Local().Format(time.DateOnly), Served: []string{"cursor:ev-b"}}); err != nil {
		t.Fatal(err)
	}
	usd := func(v float64) *float64 { return &v }
	runIn, runCost := int64(1000), 0.056644
	calls := func(time.Time) ([]plugin.OutsideCall, error) {
		return []plugin.OutsideCall{
			{RID: "ev-before", T: through.Add(-time.Hour).UnixMilli(), Model: "auto", In: 5},
			{RID: "ev-own-old", T: through.Add(-time.Hour).UnixMilli(), Model: "auto", In: 5, Own: true},
			{RID: "ev-old", T: now.Add(-7 * time.Hour).UnixMilli(), Model: "auto", In: 7, Cost: usd(0.02)},
			{RID: "ev-run", T: now.Add(-90 * time.Minute).UnixMilli(), Model: "claude-4.6-opus-high-thinking", In: runIn, Cost: usd(runCost)},
			{RID: "ev-young", T: now.Add(-10 * time.Minute).UnixMilli(), Model: "auto", In: 3},
			{RID: "ev-own", T: now.Add(-2 * time.Hour).UnixMilli(), Model: "auto", In: 9, Own: true},
			{RID: "ev-b", T: now.Add(-2 * time.Hour).UnixMilli(), Model: "auto", In: 11},
		}, nil
	}
	asked := fakeOutside(t, now, calls)
	clock := now
	outsideIO.now = func() time.Time { return clock }
	written := func() map[string]Record {
		out := map[string]Record{}
		for _, r := range Load(time.Time{}) {
			if r.Source == SourceReported {
				out[r.RequestID] = r
			}
		}
		return out
	}
	read := func(at time.Duration) map[string]Record {
		clock = now.Add(at)
		ReadOutsideCalls(context.Background())
		return written()
	}
	if w := read(0); len(w) != 1 || w["cursor:ev-old"].RequestID == "" {
		t.Fatalf("first reading wrote %v, want ev-old alone", w)
	}
	runIn, runCost = 25000, 1.186330 // still running
	if w := read(outsideEvery); len(w) != 1 {
		t.Fatalf("a changed call written: %v", w)
	}
	w := read(2 * outsideEvery) // as it was
	if r := w["cursor:ev-run"]; len(w) != 2 || r.Input != 25000 || r.OwnCost == nil || *r.OwnCost != 1.186330 {
		t.Fatalf("the run written as %+v, of %v", r, w)
	}
	if w := read(outsideSettle - 10*time.Minute + outsideEvery); len(w) != 3 || w["cursor:ev-young"].RequestID == "" {
		t.Fatalf("an hour on, %v", w)
	}
	for rid := range written() {
		if rid == "cursor:ev-own" || rid == "cursor:ev-own-old" || rid == "cursor:ev-b" || rid == "cursor:ev-before" {
			t.Fatalf("%s written", rid)
		}
	}
	served := map[string]bool{}
	for _, rids := range ServedDays(now.Add(-outsideBack)) {
		for _, rid := range rids {
			served[rid] = true
		}
	}
	if len(served) != 2 || !served["cursor:ev-own"] || !served["cursor:ev-own-old"] {
		t.Fatalf("served %v", served)
	}
	// the first went 30 days back, for the plugin's own; the next from
	// the gateway's last call on, then from the run it left pending
	if !(*asked)[0].Equal(now.Add(-outsideBack)) || !(*asked)[1].Equal(now.Add(-90*time.Minute)) {
		t.Fatalf("asked from %v", *asked)
	}
}
