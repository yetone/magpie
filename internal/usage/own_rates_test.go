package usage

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// add counts into h what plus would, in place, and leaves o alone.
func TestSpeedHistAddIsPlus(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	hist := func(n int) speedHist {
		var h speedHist
		for range n {
			h.inc(uint16(rnd.IntN(60)), uint32(1+rnd.IntN(5)))
		}
		return h
	}
	for round := range 2000 {
		h, o := hist(rnd.IntN(30)), hist(rnd.IntN(30))
		if round%3 == 0 {
			h = slices.Grow(h, rnd.IntN(40)) // room to grow into
		}
		want := h.plus(o)
		oWas := slices.Clone(o)
		got := slices.Clone(h)
		if round%3 == 0 {
			got = slices.Grow(got, rnd.IntN(40))
		}
		got.add(o)
		if !slices.Equal(got, want) {
			t.Fatalf("round %d: %v add %v = %v, plus says %v", round, h, o, got, want)
		}
		if !slices.Equal(o, oWas) {
			t.Fatalf("round %d: add changed what it added, %v to %v", round, oWas, o)
		}
	}
}

// ratesLog is a log of n timed replies over 30 days, of several models
// and speeds, so a page's sums each count hundreds of cells' speeds.
func ratesLog(t testing.TB, n int) {
	t.Helper()
	os.MkdirAll(filepath.Dir(Path()), 0700)
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	now := Clock()
	old := now.AddDate(0, 0, -30)
	models := []string{"m", "m2", "m3", "m4"}
	for i := range n {
		r := Record{Time: old.Add(time.Duration(i) * 30 * 24 * time.Hour / time.Duration(n)), Agent: "codex", Provider: "relay",
			Model: models[i%len(models)], Session: "s", Input: 10, Output: 1000 + (i*37)%3000, Status: 200,
			TTFT: int64(300 + (i%7)*100), Millis: int64(2000 + (i*53)%8000)}
		if i == n-1 {
			r.Time = now
		}
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// A page counts its sums' speeds into histograms of its own, in place
// (ownRates): it allocates a few times per sum, not twice per cell each
// sum adds, and the cells' own Rates, shared by every page, stay as they
// were, so a page asked again says the same.
func TestRequestPageCountsSpeedsInPlace(t *testing.T) {
	pageHome(t)
	ratesLog(t, 6000)
	first := QueryPage(All, Filter{}, 0, 50)
	if first.Sum.Rates == nil || len(first.Sum.Rates.Speed) < 40 {
		t.Fatalf("the page's sum has %v speeds, want 40 bins or more", first.Sum.Rates)
	}
	was, _ := json.Marshal(first)
	QueryPage(All, Filter{Model: "m2"}, 0, 50)
	again := QueryPage(All, Filter{}, 0, 50)
	if now, _ := json.Marshal(first); string(now) != string(was) {
		t.Fatal("asking for more pages changed the first one")
	}
	if got, _ := json.Marshal(again); string(got) != string(was) {
		t.Fatal("the page asked again differs from the first")
	}
	if raceOn {
		return
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	n := testenv.AllocsPerRun(3, func() {
		Append(Record{Agent: "codex", Provider: "relay", Model: "m", Input: 1, Status: 200})
		QueryPage(All, Filter{}, 0, 50)
	})
	runtime.ReadMemStats(&b)
	t.Logf("%.0f allocations, %.2f MB a page", n, float64(b.TotalAlloc-a.TotalAlloc)/4/1e6)
	// 11,599 times and 4.84 MB when every sum made a new Rates for each
	// cell it added; 8,145 and 2.08 MB counted in place
	if mb := float64(b.TotalAlloc-a.TotalAlloc) / 4 / 1e6; n > 9800 || mb > 3.2 {
		t.Fatalf("an append and its page allocated %.0f times, %.2f MB, want 9,800 and 3.2 MB or fewer", n, mb)
	}
}
