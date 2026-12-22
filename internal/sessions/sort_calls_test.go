package sessions

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"testing"
	"time"
)

// sortCalls sorts keys of the calls and moves each call once; the order
// is sort.SliceStable's over the calls: the later first, then the greater
// File, then the greater To, and calls alike in all three as they came.
// Ties, a zero time, one instant in two zones, a sorted and a reversed
// list are all in it.
func TestSortCallsAsStableSort(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	east := time.FixedZone("UTC+8", 8*3600)
	mk := func(n int) []Call {
		cs := make([]Call, n)
		for i := range cs {
			at := base.Add(time.Duration(r.IntN(40)) * 500 * time.Millisecond)
			switch r.IntN(10) {
			case 0:
				at = time.Time{}
			case 1:
				at = at.In(east)
			}
			cs[i] = Call{Time: at, File: fmt.Sprint("f", r.IntN(3)), To: int64(r.IntN(3)), Msg: fmt.Sprint(i)}
		}
		return cs
	}
	stable := func(cs []Call) {
		sort.SliceStable(cs, func(i, j int) bool {
			if !cs[i].Time.Equal(cs[j].Time) {
				return cs[i].Time.After(cs[j].Time)
			}
			if cs[i].File != cs[j].File {
				return cs[i].File > cs[j].File
			}
			return cs[i].To > cs[j].To
		})
	}
	check := func(name string, in []Call) {
		t.Helper()
		want := append([]Call(nil), in...)
		stable(want)
		got := append([]Call(nil), in...)
		sortCalls(got)
		for i := range want {
			if got[i].Msg != want[i].Msg || !got[i].Time.Equal(want[i].Time) || got[i].Time.Location() != want[i].Time.Location() {
				t.Fatalf("%s: call %d is %s at %v, want %s at %v", name, i, got[i].Msg, got[i].Time, want[i].Msg, want[i].Time)
			}
		}
	}
	for _, n := range []int{0, 1, 2, 3, 17, 1000, 20000} {
		cs := mk(n)
		check(fmt.Sprint("random ", n), cs)
		sorted := append([]Call(nil), cs...)
		stable(sorted)
		check(fmt.Sprint("sorted ", n), sorted)
		reversed := append([]Call(nil), sorted...)
		for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
			reversed[i], reversed[j] = reversed[j], reversed[i]
		}
		check(fmt.Sprint("reversed ", n), reversed)
	}
}
