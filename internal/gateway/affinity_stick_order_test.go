package gateway

import (
	"cmp"
	"math/rand/v2"
	"testing"
	"time"
)

// TestStickOrderSortsAsCompare holds stickOrder to the order Time.Compare
// gave a write of affinity.json: for times read from the file (no
// monotonic reading), in any zone, a nanosecond apart, and past the year
// 2262 that Unix nanoseconds can't hold.
func TestStickOrderSortsAsCompare(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	zones := []*time.Location{time.UTC, time.FixedZone("x", 8*3600), time.FixedZone("y", -5*3600-1800), time.Local}
	now := time.Now().Round(0)
	pick := func() time.Time {
		var tm time.Time
		switch r.IntN(5) {
		case 0:
			tm = now.Add(-time.Duration(r.Int64N(int64(30 * 24 * time.Hour))))
		case 1:
			tm = now.Add(time.Duration(r.IntN(3)) - 1) // a nanosecond either side
		case 2:
			tm = time.Date(2262+r.IntN(8000), time.Month(1+r.IntN(12)), 1+r.IntN(28), r.IntN(24), 0, 0, r.IntN(1e9), time.UTC)
		case 3:
			tm = time.Unix(stickOrderMaxSec-1+r.Int64N(3), r.Int64N(1e9))
		default:
			tm = now.Add(time.Duration(r.Int64N(int64(1000 * time.Hour))))
		}
		return tm.In(zones[r.IntN(len(zones))])
	}
	told, bigs := 0, 0
	for range 200000 {
		a, b := pick(), pick()
		want := a.Compare(b)
		got := cmp.Compare(stickOrder(a), stickOrder(b))
		if a.Unix() >= stickOrderMaxSec && b.Unix() >= stickOrderMaxSec {
			bigs++
			if got != 0 {
				t.Fatalf("%v and %v both past 2262 sort %d, want equal", a, b, got)
			}
			continue
		}
		if got != want {
			t.Fatalf("%v vs %v: stickOrder sorts %d, Time.Compare %d", a, b, got, want)
		}
		told++
	}
	if told < 100000 || bigs == 0 {
		t.Fatalf("compared %d, %d past 2262: the cases aren't reached", told, bigs)
	}
}
