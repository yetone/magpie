package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// named gives the computer in use a name of its own, as a host name says
// it, so that two computers of one test are told apart by it.
func named(t *testing.T, name string) {
	t.Helper()
	p := filepath.Join(filepath.Dir(provider.Path()), "usage-computer.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"name": name})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, got := usage.Computer(); got != name {
		t.Fatalf("named %q, is %q", name, got)
	}
}

// Two synced computers, one passing its agents' calls on to the other (a
// Remote magpie provider; rgb_cn on X): each call is counted once on both,
// and every day of the heatmap is the same on both. The one the calls were
// passed on to recorded each again, with Via naming the agent's computer,
// and counted it beside that computer's own row brought by sync: one day
// was 158 requests and 61M tokens there, 80 and 30M on the agent's
// computer. A call passed on from a computer that doesn't sync is still
// counted where it arrived, and so is one from before the agent's
// computer's first call kept there.
func TestUsagePassedOnCountedOnce(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Usage: true}
	sync := func(t *testing.T) {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.UsageError != "" || !v.Usage {
			t.Fatalf("usage not shared: %+v", v)
		}
	}
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })

	// b, the agents' computer, named studio.lan; a magpie names itself
	// "studio" when it passes a call on, its host name to the first dot
	a, b := newComputer(t), newComputer(t)
	b.use(t)
	named(t, "studio.lan")
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	// each of b's calls, and a's row of it a second later, as a's gateway
	// records a call b passed on
	var passed []usage.Record
	for _, c := range []usage.Record{
		call(now.Add(-2*time.Hour), "deepseek-chat", 1000),
		call(now.AddDate(0, 0, -1), "deepseek-reasoner", 2000),
		call(now.AddDate(0, 0, -100), "deepseek-chat", 4000), // past the 90 days b shares
	} {
		usage.Append(c)
		c.Time = c.Time.Add(time.Second)
		c.Via = "studio"
		passed = append(passed, c)
	}
	usage.Append(call(now.Add(-time.Hour), "deepseek-chat", 7)) // never reached a
	sync(t)

	// a: its own call, the calls b passed on, and one from a laptop that
	// doesn't sync
	a.use(t)
	named(t, "office")
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(now.Add(-3*time.Hour), "deepseek-chat", 30))
	for _, r := range passed {
		usage.Append(r)
	}
	laptop := call(now.AddDate(0, 0, -3), "deepseek-chat", 500)
	laptop.Via = "laptop"
	usage.Append(laptop)
	// read before b's days are here: the pages' caches don't keep it
	if p := usage.QueryPage(usage.All, usage.Filter{}, 0, 100); p.Total != 5 || p.Sum.Input != 7530 {
		t.Fatalf("a before sync: %d rows, %d in", p.Total, p.Sum.Input)
	}
	usage.HeatmapOf(usage.Filter{})
	usage.SummarizeAllTopIn(usage.All, 10, nil)
	sync(t)
	b.use(t)
	sync(t)

	type seen struct {
		rows, in int
		days     map[string]usage.Day
	}
	look := func(t *testing.T) seen {
		t.Helper()
		p := usage.QueryPage(usage.All, usage.Filter{}, 0, 100)
		s := seen{rows: p.Total, in: p.Sum.Input, days: map[string]usage.Day{}}
		for _, d := range usage.HeatmapOf(usage.Filter{}).Days {
			s.days[d.Date] = d
		}
		return s
	}
	onB := look(t)
	a.use(t)
	onA := look(t)

	// b: its four, a's one
	if onB.rows != 5 || onB.in != 7037 {
		t.Fatalf("b: %d rows, %d in; want 5, 7037", onB.rows, onB.in)
	}
	// a: its own, the laptop's, its row of b's call past b's days, and
	// b's three kept here; never b's calls twice
	if onA.rows != 6 || onA.in != 7537 {
		t.Fatalf("a: %d rows, %d in; want 6, 7537", onA.rows, onA.in)
	}
	laptopDay := laptop.Time.Format(time.DateOnly)
	if d := onA.days[laptopDay]; d.Calls != 1 || d.Tokens != 510 {
		t.Fatalf("a, the laptop's day: %+v", d)
	}
	delete(onA.days, laptopDay)
	if len(onA.days) != len(onB.days) || len(onA.days) != 3 {
		t.Fatalf("heatmap days: a %v, b %v", onA.days, onB.days)
	}
	for day, d := range onB.days {
		if o := onA.days[day]; o.Calls != d.Calls || o.Tokens != d.Tokens {
			t.Fatalf("%s: a %d calls %d tokens, b %d calls %d tokens", day, o.Calls, o.Tokens, d.Calls, d.Tokens)
		}
	}
	// this computer, on a: the calls b passed on are b's
	if p := usage.QueryPage(usage.All, usage.Filter{Computer: usage.ThisComputer}, 0, 100); p.Total != 3 || p.Sum.Input != 4530 {
		t.Fatalf("a, this computer: %d rows, %d in", p.Total, p.Sum.Input)
	}
	// the Overview, this computer's gateway and agents alone, has no copy
	// of b's beside them: it counts every call a's gateway served
	if s := usage.SummarizeAllTopIn(usage.All, 10, nil); s.Calls != 5 || s.Input != 7530 {
		t.Fatalf("a's overview: %d calls, %d in", s.Calls, s.Input)
	}
	// the ledger (CSV, TUI) as the page
	if l := usage.LedgerOf(usage.All, usage.Filter{}); len(l.Rows) != 6 || l.Sum.Input != 7537 {
		t.Fatalf("a's ledger: %d rows, %d in", len(l.Rows), l.Sum.Input)
	}
}

// #10790: forwarded calls are still counted once when the forwarding
// computer's Name was set by hand (different from its OS host name, even
// containing spaces) or when Via fell back to the caller's IP address.
func TestUsagePassedOnHandNamedAndIPFallback(t *testing.T) {
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Usage: true}
	sync := func(t *testing.T) {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.UsageError != "" || !v.Usage {
			t.Fatalf("usage not shared: %+v", v)
		}
	}
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = oldClock })
	oldHost := usage.HostName
	t.Cleanup(func() { usage.HostName = oldHost })

	a, b := newComputer(t), newComputer(t)

	// Computer b has a hand-set display name with a space ("My Studio")
	// while its OS host name is "mbp-pro".
	b.use(t)
	usage.HostName = func() string { return "mbp-pro" }
	named(t, "My Studio")
	bID, _ := usage.Computer()
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	cIP := call(now.Add(-2*time.Hour), "deepseek-chat", 1000)
	cHist := call(now.Add(-90*time.Minute), "deepseek-chat", 1500)
	cNew := call(now.AddDate(0, 0, -1), "deepseek-reasoner", 2000)
	cOld := call(now.AddDate(0, 0, -100), "deepseek-chat", 4000) // outside 90d shared window
	for _, c := range []usage.Record{cIP, cHist, cNew, cOld} {
		usage.Append(c)
	}
	sync(t)

	// Computer a serves b's forwarded calls:
	// - cIP: Via fell back to IP "100.64.0.9", with Extra.ViaID = bID
	// - cHist: historical call before ViaID existed, Via = "mbp-pro" (matches SharedDay.Host)
	// - cNew: Via = "mbp-pro", with Extra.ViaID = bID
	// - cOld: pre-window call with Extra.ViaID = bID (must NOT be hidden)
	// - unsynced: another unsynced computer whose hostname is also "mbp-pro", ViaID = deadbeef00000001 (must NOT be hidden)
	a.use(t)
	usage.HostName = func() string { return "office-box" }
	named(t, "Office Server")
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	usage.Append(call(now.Add(-3*time.Hour), "deepseek-chat", 30))

	rIP := cIP
	rIP.RouteID, rIP.Time, rIP.Via = 1, cIP.Time.Add(time.Second), "100.64.0.9"
	usage.AppendWith(rIP, usage.Extra{ViaID: bID})

	rHist := cHist
	rHist.RouteID, rHist.Time, rHist.Via = 2, cHist.Time.Add(time.Second), "mbp-pro"
	usage.Append(rHist)

	rNew := cNew
	rNew.RouteID, rNew.Time, rNew.Via = 3, cNew.Time.Add(time.Second), "mbp-pro"
	usage.AppendWith(rNew, usage.Extra{ViaID: bID})

	rOld := cOld
	rOld.RouteID, rOld.Time, rOld.Via = 4, cOld.Time.Add(time.Second), "100.64.0.9"
	usage.AppendWith(rOld, usage.Extra{ViaID: bID})

	rUnsynced := call(now.AddDate(0, 0, -3), "deepseek-chat", 500)
	rUnsynced.RouteID, rUnsynced.Via = 5, "mbp-pro"
	usage.AppendWith(rUnsynced, usage.Extra{ViaID: "deadbeef00000001"})

	// Warm caches before sync so we verify cache invalidation too.
	if p := usage.QueryPage(usage.All, usage.Filter{}, 0, 100); p.Total != 6 || p.Sum.Input != 9030 {
		t.Fatalf("a before sync: %d rows, %d in; want 6, 9030", p.Total, p.Sum.Input)
	}
	usage.HeatmapOf(usage.Filter{})
	sync(t)

	// After sync, a sees:
	// - its own call (30)
	// - b's 3 synced calls (1000 + 1500 + 2000 = 4500)
	// - rOld past b's 90d window (4000)
	// - rUnsynced from unsynced computer with colliding hostname (500)
	// Total = 6 rows, 9030 in (zero double-counting!)
	p := usage.QueryPage(usage.All, usage.Filter{}, 0, 100)
	if p.Total != 6 || p.Sum.Input != 9030 {
		t.Fatalf("a after sync: %d rows, %d in; want 6, 9030", p.Total, p.Sum.Input)
	}
	// This computer filter on a excludes b's 3 deduplicated rows: 30 + 4000 + 500 = 4530
	if own := usage.QueryPage(usage.All, usage.Filter{Computer: usage.ThisComputer}, 0, 100); own.Total != 3 || own.Sum.Input != 4530 {
		t.Fatalf("a this computer: %d rows, %d in; want 3, 4530", own.Total, own.Sum.Input)
	}
	// Overview still counts every call a's gateway served: 6 calls, 9030 in
	if ov := usage.SummarizeAllTopIn(usage.All, 10, nil); ov.Calls != 6 || ov.Input != 9030 {
		t.Fatalf("a overview: %d calls, %d in; want 6, 9030", ov.Calls, ov.Input)
	}
	// Ledger matches QueryPage
	if l := usage.LedgerOf(usage.All, usage.Filter{}); len(l.Rows) != 6 || l.Sum.Input != 9030 {
		t.Fatalf("a ledger: %d rows, %d in; want 6, 9030", len(l.Rows), l.Sum.Input)
	}
}
