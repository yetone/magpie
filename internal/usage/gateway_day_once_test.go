package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Counting the gateway's sessions dates a call's day once a day, not
// once a call: each call's date made a string before, ~4.5 MB over the
// warm-up's 300,000 calls. Its days are still each call's own date in
// the user's zone, a call out of order and a day across a DST change
// among them.
func TestGatewayCountDatesADayOnce(t *testing.T) {
	zones := []*time.Location{time.FixedZone("far", 13*3600), time.FixedZone("west", -11*3600)}
	if la, err := time.LoadLocation("America/Los_Angeles"); err == nil {
		zones = append(zones, la)
	}
	was := time.Local
	t.Cleanup(func() { time.Local = was })
	for _, zone := range zones {
		time.Local = zone
		pageHome(t)
		if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(Path())
		if err != nil {
			t.Fatal(err)
		}
		enc := json.NewEncoder(f)
		start := time.Date(2026, 11, 0, 21, 0, 0, 0, zone) // Oct 31st, a night before DST ends
		const n = 9000
		want := map[string]int{}
		for i := range n {
			at := start.Add(time.Duration(i) * 37 * time.Second)
			if i%50 == 7 {
				at = at.AddDate(0, 0, -1) // a call the day before, logged late
			}
			r := Record{Time: at, Agent: "pi", Session: "s", Provider: "p", Model: "m", Input: 1 + i%5, Status: 200}
			if i%11 == 3 {
				r.TierSent = "priority"
			}
			want[at.In(zone).Format(time.DateOnly)] += r.Input
			if err := enc.Encode(r); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		snap := readLogSnapshot()
		alias := provider.UsageAlias()
		buildGatewaySessions(snap, time.Time{}, nil, alias)
		runtime.GC()
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		got, days := buildGatewaySessions(snap, time.Time{}, nil, alias)
		runtime.ReadMemStats(&b)
		if len(got) != 1 || len(got[0].Daily) != len(want) || len(days) != len(want) {
			t.Fatalf("%s: %d sessions, days %+v, want %v", zone, len(got), days, want)
		}
		for _, d := range got[0].Daily {
			if d.Input != want[d.Date] {
				t.Fatalf("%s: %s counted %d input, want %d (%v)", zone, d.Date, d.Input, want[d.Date], want)
			}
		}
		mallocs := b.Mallocs - a.Mallocs
		t.Logf("%s: %d calls over %d days counted in %d allocations, %d bytes", zone, n, len(want), mallocs, b.TotalAlloc-a.TotalAlloc)
		if raceOn {
			continue
		}
		// old: 18,565 (two a call: its date, and pricing's tierKey); now
		// ~9,940 (tierKey's alone)
		if mallocs > n+n/4 {
			t.Fatalf("%s: %d calls counted in %d allocations, want %d or fewer", zone, n, mallocs, n+n/4)
		}
	}
}
