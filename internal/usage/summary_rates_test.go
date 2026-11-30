package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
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
		copyRates = true
		want := ratesSummary(p.shown(), now, recs)
		copyRates = false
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
			copyRates = true
			want := summarizeFrom(p.shown(), now, snapshot.first, snapshot.keyProviders, func(fn func(Record)) { snapshot.visit(p.Since(now), fn) })
			copyRates = false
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
