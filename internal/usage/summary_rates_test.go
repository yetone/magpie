package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/testenv"
)

// ratesRecord is the i-th of a month of timed calls, at speeds spread over
// a few hundred of a histogram's bins.
func ratesRecord(now time.Time, i int) Record {
	r := foldRecord(now, i)
	r.Output = 50 + (i*7919)%1300
	r.TTFT = int64(300 + (i*104729)%4000)
	r.Millis = r.TTFT + int64(500+(i*15485863)%60000)
	if i%23 == 0 {
		r.Status = 529
	}
	if i%29 == 0 {
		r.Status, r.ErrType = StatusCanceled, CanceledErrType
	}
	return r
}

func ratesSummary(p Period, now time.Time, recs []Record) Summary {
	return summarizeFrom(p, now, recs[len(recs)-1].Time, map[string]bool{"relay": true}, func(fn func(Record)) {
		for i := len(recs) - 1; i >= 0; i-- {
			fn(recs[i])
		}
	})
}

// A summary's speeds and floors are counted into each sum's own histogram
// in place, to the same sums, medians and bytes as copying the histogram
// for every call (972a667bb), which allocated ~14 KB a call and kept a
// month of a million calls on the Usage page for 8 to 13 s (xuanwo on X).
func TestSummaryRatesCountedInPlace(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	recs := make([]Record, 20000)
	for i := range recs {
		recs[i] = ratesRecord(now, i)
	}
	for _, p := range []Period{Today, Week, Month, All} {
		addEach = true
		want := ratesSummary(p.shown(), now, recs)
		addEach = false
		got := ratesSummary(p.shown(), now, recs)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: in place\n%+v\ncopied\n%+v", p, got.Totals, want.Totals)
		}
		gj, _ := json.Marshal(got)
		wj, _ := json.Marshal(want)
		if string(gj) != string(wj) {
			t.Fatalf("%s: the JSON differs", p)
		}
		if p == Month && (got.Rates == nil || len(got.Rates.Speed) < 100) {
			t.Fatalf("%s: speeds %+v; the calls should spread over hundreds of bins", p, got.Rates)
		}
	}

	// what a call costs to count, the copying way ~14 KB at this spread
	var ms runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&ms)
	before := ms.TotalAlloc
	s := ratesSummary(Month.shown(), now, recs)
	runtime.ReadMemStats(&ms)
	per := (ms.TotalAlloc - before) / uint64(len(recs))
	if per > 2048 {
		t.Fatalf("counting a month allocated %d bytes a call (%d calls, %d speed bins)", per, s.Calls, len(s.Rates.Speed))
	}
	t.Logf("%d bytes a call", per)
}

// A summary counted on from a period's prefix shares the prefix's
// histograms, so counting in place must never write into them: summaries
// counted on over calls coming in, a block's edge and a written-over log
// are each the summary counted afresh by copying.
func TestSummaryRatesCountedOnLeavesThePrefix(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	write := func(n int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(Path()), 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(Path())
		if err != nil {
			t.Fatal(err)
		}
		enc := json.NewEncoder(f)
		for i := n - 1; i >= 0; i-- {
			if err := enc.Encode(ratesRecord(now, i)); err != nil {
				f.Close()
				t.Fatal(err)
			}
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	periods := []Period{Today, Week, Month, All}
	check := func(step string) {
		t.Helper()
		snapshot := readLogSnapshot()
		for _, p := range periods {
			got := SummarizeTop(p, -1)
			addEach = true
			want := summarizeFrom(p.shown(), now, snapshot.first, snapshot.keyProviders, func(fn func(Record)) { snapshot.visit(p.Since(now), fn) })
			addEach = false
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s, %s: counted on\n%+v\ncopied afresh\n%+v", step, p, got.Totals, want.Totals)
			}
			if got.Rates == nil {
				t.Fatalf("%s, %s: no speeds", step, p)
			}
		}
	}
	write(3*logBlockRows + 100)
	check("first")
	for i := 0; i < logBlockRows+50; i++ {
		r := ratesRecord(now, i)
		r.Time = now.Add(-time.Duration(i) * time.Second)
		Append(r)
		if i == 0 || i == 1 || i == 600 {
			check(fmt.Sprint("appended ", i+1))
		}
	}
	check("appended a block")
	check("again")
	write(2*logBlockRows + 7)
	check("written over")
}

// shareRecord is ratesRecord with everything a sum counts of a call, on
// some calls and not on others.
func shareRecord(now time.Time, i int) Record {
	r := ratesRecord(now, i)
	r.Input, r.Reasoning = 900+i%700, i%5*11
	r.CacheRead, r.CacheWrite, r.CacheWrite1h = i%3*4000, i%4*300, i%4*100
	r.UpBytes, r.DownBytes, r.ImageFilesSaved = i%6*1000, i%9*70, i%7*3
	if i%2 == 0 {
		r.UpParts = &UpParts{System: 100 + i%13, Tools: 200 + i%17, Images: i % 19}
	}
	if i%5 == 0 {
		cost := float64(i%97) / 7
		r.OwnCost = &cost
	}
	if i%4 == 1 {
		credits := float64(i%31) / 3
		r.Credits = &credits
	}
	switch i % 11 {
	case 1:
		r.Agent = "magpie-router/1"
	case 2:
		r.Agent = "magpie-search/1"
		r.HandedOn = true
	case 3:
		r.HandedOn = true
	case 4:
		r.Tries = 3
	case 5:
		r.CacheUnknown = true
	case 6:
		r.Status, r.ErrType = 502, LoopErrType
	case 7:
		r.TTFT = 0
	}
	if i%6 == 0 {
		r.CallerKeyID, r.CallerKeyName = fmt.Sprint("caller", i%3), fmt.Sprint("name", i%12)
	}
	if i%8 == 0 {
		r.ProviderAccount = fmt.Sprint("account", i%3)
	}
	return r
}

// A call is in up to eight of a summary's sums, and what it adds is worked
// out once and added to each: every figure of every sum is what counting
// the call into that sum alone gives, magpie's own share of a group too.
func TestSummaryCountsACallsShareOnce(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	recs := make([]Record, 12000)
	for i := range recs {
		recs[i] = shareRecord(now, i)
	}
	// newest first, the last the log's first
	slices.SortStableFunc(recs, func(a, b Record) int { return b.Time.Compare(a.Time) })
	defer func() { addEach = false }()
	for _, p := range []Period{Today, Week, Month, All} {
		addEach = true
		want := ratesSummary(p.shown(), now, recs)
		addEach = false
		got := ratesSummary(p.shown(), now, recs)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: by share\n%+v\neach alone\n%+v", p, got.Totals, want.Totals)
		}
		if p != All {
			continue
		}
		// what the calls above don't have would go unseen
		sums := reflect.ValueOf(want.Totals)
		for i := range sums.NumField() {
			switch name := sums.Type().Field(i).Name; name {
			case "FloorOut", "FloorMs", "FloorN": // told of a session file's calls, which the log has none of
			default:
				if sums.Field(i).IsZero() {
					t.Errorf("no call of this test counts in %s", name)
				}
			}
		}
		if len(got.CallerKeys) == 0 || len(got.ProviderKeys) == 0 || len(got.Accounts) == 0 || len(got.Sessions) == 0 {
			t.Errorf("groups left out: %d caller keys, %d keys, %d accounts, %d sessions", len(got.CallerKeys), len(got.ProviderKeys), len(got.Accounts), len(got.Sessions))
		}
		// magpie's own share is no part of Totals: each set's, against
		// the calls of its providers counted into one group
		price := Pricer()
		for _, gs := range [][]Group{got.Models, got.ProviderKeys, got.Accounts} {
			var own OwnShare
			of := map[string]bool{}
			for _, g := range gs {
				own.Calls, own.Tokens, own.Cost = own.Calls+g.Own.Calls, own.Tokens+g.Own.Tokens, own.Cost+g.Own.Cost
				of[g.Provider] = true
			}
			var alone Group
			for _, r := range recs {
				if of[r.Provider] && !r.IsRejected() {
					alone.addOwn(r, price(r))
				}
			}
			if want := alone.Own; own.Calls != want.Calls || own.Tokens != want.Tokens || math.Abs(own.Cost-want.Cost) > 1e-6*want.Cost || want.Calls == 0 || want.Cost == 0 {
				t.Errorf("magpie's own calls: %+v, want %+v", own, want)
			}
		}
	}
}

// A floor of a share is counted into each sum as a speed is. The log's own
// calls have none; a share must not lose one all the same.
func TestSummaryCountsASharesFloor(t *testing.T) {
	var c summaryCounts
	held := (*Rates)(nil).withFloor(50, 1000).withSpeed(20, 1000)
	before := (*Rates)(nil).withFloor(50, 1000).withSpeed(20, 1000)
	got, want := Totals{Calls: 1, Rates: held}, Totals{Calls: 1, Rates: before}
	for _, n := range []int{50, 7, 900, 7} {
		s := callShare{sum: Totals{Calls: 1, FloorOut: n, FloorMs: 1000, FloorN: 1}, rates: (*Rates)(nil).withFloor(n, 1000)}
		c.count(&got, &s)
		one := s.sum
		one.Rates = s.rates
		want.plus(&one)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("counted %+v with %+v, want %+v with %+v", got, got.Rates, want, want.Rates)
	}
	if !reflect.DeepEqual(held, before) {
		t.Errorf("the Rates another sum holds were written to: %+v", held)
	}
}

// Counting a call allocates its one speed and no more, however many sums
// it is in: 0.5 a call over these, of which not all have a speed. It was 2.3
// when each sum worked the call out for itself.
func TestSummaryWorksOutACallOnce(t *testing.T) {
	if raceOn {
		t.Skip("-race allocates on its own")
	}
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	u := newSummaryRun(Month, now, now.AddDate(0, 0, -31), nil)
	u.priceOf = func(Record) *catalog.Price { return nil } // pricing a call has a cost of its own
	var rows []Record
	for i := range 256 {
		if r := shareRecord(now, i); r.TTFT > 0 {
			r.Time = now.Add(-time.Duration(i) * time.Minute)
			rows = append(rows, r)
		}
	}
	hosts := newSummaryHosts()
	for _, r := range rows {
		hosts.note(r, u.since)
	}
	keyed := u.keying(hosts)
	keyed.keyProviders["relay"] = true
	c := u.newCounts()
	pass := func() {
		for _, r := range rows {
			c.add(u, &keyed, r)
		}
	}
	pass()
	if n := testenv.AllocsPerRun(10, pass) / float64(len(rows)); n > 1 {
		t.Fatalf("%.1f allocations a call", n)
	}
}
