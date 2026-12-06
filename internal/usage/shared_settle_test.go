package usage

import (
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

// settleHome is reportedHome with the kept days' index forgotten.
func settleHome(t *testing.T) {
	t.Helper()
	reportedHome(t)
	forget := func() {
		settleMu.Lock()
		settled.files = nil
		settleMu.Unlock()
	}
	forget()
	t.Cleanup(forget)
}

// reportedCopies are the page's reported rows as "<rid>@<computer>" (this
// computer's is "this"), sorted, and their cost.
func reportedCopies(t *testing.T, f Filter) ([]string, float64) {
	t.Helper()
	f.Through = SourceReported
	p := QueryPage(All, f, 0, 500)
	var out []string
	cost := 0.0
	for _, r := range p.Rows {
		c := r.Computer
		if c == "" {
			c = "this"
		}
		out = append(out, r.RequestID+"@"+c)
		cost += r.Cost
	}
	slices.Sort(out)
	return out, cost
}

// One Cursor account signed in on three computers (fivvvvvv,
// plugins#1835): each lists the account's every call and shares it, so a
// call is in this computer's log and in both others' days, one of them
// read mid-run. It counts once, on every view the Usage page has (the
// Overview counts this computer's log alone, so its own copy): this
// computer's own row when it has one, else the latest copy (the same one
// on every computer); and a call another computer's gateway served itself
// is that computer's gateway row, never a reported copy too.
func TestReportedCallCountedOnceAcrossComputers(t *testing.T) {
	settleHome(t)
	const a, b = "aaaa0000aaaa0000", "bbbb0000bbbb0000"
	at := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	day := at.Local().Format(time.DateOnly)
	rep := func(rid string, in int, usd float64) SharedCall {
		return SharedCall{Record: Record{Time: at, Agent: "cursor", Provider: "cursor", Model: "claude-4.6-opus-high-thinking", Input: in, Output: 10, Status: 200, RequestID: rid, OwnCost: &usd}, Source: SourceReported}
	}
	gw := func(rid string) SharedCall {
		usd := 0.01
		return SharedCall{Record: Record{Time: at, Agent: "claude", Provider: "cursor", Model: "auto", Input: 100, Output: 10, Status: 200, RequestID: rid, OwnCost: &usd}}
	}
	// the reporter's: $0.056644 read mid-run on A, $1.186330 at its end on B
	const run = "cursor:8b7296d7-4a1e-4c55-9c0e-6f0f1a2b3c4d"
	own := 0.5
	if took, err := IngestReported([]Record{{Time: at, Agent: "cursor", Provider: "cursor", Model: "auto", Input: 1, Status: 200, RequestID: "cursor:own", OwnCost: &own}}); err != nil || !took[0] {
		t.Fatal(took, err)
	}
	dayA := SharedDay{Computer: a, Name: "A", Day: day, Calls: []SharedCall{
		rep(run, 1000, 0.056644), rep("cursor:own", 1, 0.4), rep("cursor:same", 50, 0.3), rep("cursor:served-by-b", 70, 0.2), gw("gw-a"),
	}}
	dayB := SharedDay{Computer: b, Name: "B", Day: day, Calls: []SharedCall{
		rep(run, 25000, 1.186330), rep("cursor:own", 1, 0.45), rep("cursor:same", 50, 0.3), gw("gw-b"),
	}, Served: []string{"cursor:served-by-b"}}
	for _, d := range []SharedDay{dayA, dayB} {
		if err := KeepShared(d); err != nil {
			t.Fatal(err)
		}
	}
	SettleShared()

	want := []string{"cursor:own@this", "cursor:same@" + a, run + "@" + b}
	wantCost := 0.5 + 0.3 + 1.186330
	check := func(when string, want []string, wantCost float64, gws int) {
		t.Helper()
		got, cost := reportedCopies(t, Filter{})
		want = slices.Sorted(slices.Values(want))
		if !slices.Equal(got, want) || math.Abs(cost-wantCost) > 1e-9 {
			t.Fatalf("%s: reported rows %v cost %v, want %v cost %v", when, got, cost, want, wantCost)
		}
		p := QueryPage(All, Filter{}, 0, 500)
		if p.Reported.Calls != len(want) || math.Abs(p.Reported.Cost-wantCost) > 1e-9 || p.Total != len(want)+gws {
			t.Fatalf("%s: page total %d, reported %+v", when, p.Total, p.Reported)
		}
		// each computer's own view, and the computers' shares, add up to it
		calls, usd := 0, 0.0
		for _, c := range []string{ThisComputer, a, b} {
			q := QueryPage(All, Filter{Computer: c}, 0, 500)
			calls += q.Sum.Calls
			usd += q.Sum.Cost
		}
		if calls != p.Sum.Calls || math.Abs(usd-p.Sum.Cost) > 1e-9 {
			t.Fatalf("%s: the computers' views add to %d calls $%v, the page %d $%v", when, calls, usd, p.Sum.Calls, p.Sum.Cost)
		}
		calls, usd = 0, 0
		for _, s := range p.Computers {
			calls += s.Calls
			usd += s.Cost
		}
		if calls != p.Sum.Calls || math.Abs(usd-p.Sum.Cost) > 1e-9 {
			t.Fatalf("%s: the page's computers add to %d calls $%v, the page %d $%v: %+v", when, calls, usd, p.Sum.Calls, p.Sum.Cost, p.Computers)
		}
		if rows, sum, _ := Ledger(All, Filter{}); len(rows) != p.Total || math.Abs(sum.Cost-p.Sum.Cost) > 1e-9 {
			t.Fatalf("%s: ledger %d rows $%v, the page %d $%v", when, len(rows), sum.Cost, p.Total, p.Sum.Cost)
		}
		// the Overview is this computer's log alone: its own view
		here := QueryPage(All, Filter{Computer: ThisComputer}, 0, 500).Sum
		if s := Summarize(All); s.Calls != here.Calls || math.Abs(s.Cost-here.Cost) > 1e-9 {
			t.Fatalf("%s: overview %d calls $%v, this computer's view %d $%v", when, s.Calls, s.Cost, here.Calls, here.Cost)
		}
	}
	check("settled", want, wantCost, 2)

	// settled again with nothing new, no day is written
	fa, _ := os.Stat(sharedFile(a, day))
	SettleShared()
	if fa2, _ := os.Stat(sharedFile(a, day)); !fa2.ModTime().Equal(fa.ModTime()) || fa2.Size() != fa.Size() {
		t.Fatal("a settled day was written again")
	}

	// a sync brings A's day in whole again: settled again
	if err := KeepShared(dayA); err != nil {
		t.Fatal(err)
	}
	SettleShared()
	check("A's day again", want, wantCost, 2)

	// B's day goes: A's copies count, the one B served too
	DropShared(b, day)
	SettleShared()
	check("B's day gone", []string{"cursor:own@this", "cursor:same@" + a, "cursor:served-by-b@" + a, run + "@" + a}, 0.5+0.3+0.2+0.056644, 1)

	// this computer reads one itself: A's copy is held from then on
	same := 0.31
	if _, err := IngestReported([]Record{{Time: at, Agent: "cursor", Provider: "cursor", Model: "auto", Input: 50, Status: 200, RequestID: "cursor:same", OwnCost: &same}}); err != nil {
		t.Fatal(err)
	}
	check("read here too", []string{"cursor:own@this", "cursor:same@this", "cursor:served-by-b@" + a, run + "@" + a}, 0.5+0.31+0.2+0.056644, 1)
}

// Days kept before this (an upgrade) hold every copy: the first settle
// counts each once, and a key's spend from them is unchanged, since
// reported calls are no key's spend.
func TestReportedCopiesKeptBeforeSettledOnce(t *testing.T) {
	settleHome(t)
	at := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	day := at.Local().Format(time.DateOnly)
	ids := []string{"cccc0000cccc0000", "dddd0000dddd0000", "eeee0000eeee0000"}
	for i, id := range ids {
		var calls []SharedCall
		for n := range 20 {
			usd := float64(n+1) / 100
			if i == 1 && n%2 == 0 {
				usd /= 10 // read mid-run on the second computer
			}
			calls = append(calls, SharedCall{Record: Record{Time: at.Add(time.Duration(n) * time.Second), Agent: "cursor", Provider: "cursor", Model: "auto", Input: 10, Status: 200, RequestID: "cursor:ev-" + string(rune('a'+n)), OwnCost: &usd}, Source: SourceReported})
		}
		if err := KeepShared(SharedDay{Computer: id, Day: day, Calls: calls}); err != nil {
			t.Fatal(err)
		}
	}
	if p := QueryPage(All, Filter{}, 0, 500); p.Reported.Calls != 60 {
		t.Fatalf("before settling: %d reported", p.Reported.Calls)
	}
	SettleShared()
	p := QueryPage(All, Filter{}, 0, 500)
	want := 0.0
	for n := range 20 {
		want += float64(n+1) / 100
	}
	if p.Reported.Calls != 20 || math.Abs(p.Reported.Cost-want) > 1e-9 {
		t.Fatalf("settled: %d reported, $%v, want 20, $%v", p.Reported.Calls, p.Reported.Cost, want)
	}
	// the first computer's full copies count, not the second's partial ones
	for _, r := range p.Rows {
		if r.Computer != ids[0] {
			t.Fatalf("a copy of %s counted from %s", r.RequestID, r.Computer)
		}
	}
}
