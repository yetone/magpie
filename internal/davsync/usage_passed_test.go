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
