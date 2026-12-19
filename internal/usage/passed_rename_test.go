package usage

import (
	"testing"
	"time"
)

func TestPassedComputerRename(t *testing.T) {
	settleHome(t)
	first := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	fifth := first.AddDate(0, 0, 4)
	keep := func(id, name string, at time.Time) {
		t.Helper()
		if err := KeepShared(SharedDay{Computer: id, Name: name, Day: at.Format(time.DateOnly), Calls: []SharedCall{{Record: Record{Time: at}}}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(via string, at time.Time, want bool) {
		t.Helper()
		if got := readCleared().passedOn(&Record{Via: via, Time: at}); got != want {
			t.Errorf("%s at %s: got %t, want %t", via, at, got, want)
		}
	}
	keep("abcdef12", "studio.local", first)
	check("studio", first, true)
	keep("abcdef12", "desk.local", fifth)
	check("studio", first, true)
	check("STUDIO.local", first, true)
	check("studio", first.Add(time.Nanosecond), false)
	check("studio", first.Add(12*time.Hour), false)
	check("desk", first, false)
	check("desk", fifth, true)
	check("studio", fifth, false)
	keep("abcdef13", "studio.local", fifth.Add(time.Hour))
	check("studio", first, true)
	check("studio", fifth, false)
	check("studio", fifth.Add(time.Hour), true)
}

func TestPassedRenameBoundaries(t *testing.T) {
	first := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	local := time.FixedZone("UTC+8", 8*3600)
	for _, tc := range []struct {
		label, name string
		servedOnly  bool
	}{
		{"rename", "desk", false},
		{"empty", "", false},
		{"served", "desk", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			settleHome(t)
			keep := func(name string, at time.Time, calls ...time.Time) {
				t.Helper()
				d := SharedDay{Computer: "abcdef12", Name: name, Day: at.In(local).Format(time.DateOnly), Served: []string{"provider"}}
				for _, ts := range calls {
					d.Calls = append(d.Calls, SharedCall{Record: Record{Time: ts}})
				}
				if err := KeepShared(d); err != nil {
					t.Fatal(err)
				}
			}
			check := func(via string, at time.Time, want bool) {
				t.Helper()
				if got := readCleared().passedOn(&Record{Via: via, Time: at}); got != want {
					t.Errorf("%s at %s: got %t, want %t", via, at, got, want)
				}
			}
			last := first.Add(time.Hour)
			keep("studio", first, last, first)
			fifth := first.AddDate(0, 0, 4)
			if tc.servedOnly {
				keep(tc.name, fifth)
			} else {
				keep(tc.name, fifth, fifth)
			}
			check("studio", first, true)
			check("studio", last, true)
			check("studio", last.Add(time.Nanosecond), false)
			check("studio", first.Add(6*time.Hour), false)
			check("studio", fifth.AddDate(0, 0, 1), false)
			check("desk", fifth, tc.name == "desk" && !tc.servedOnly)
			back := fifth.AddDate(0, 0, 2)
			keep("studio", back, back)
			check("studio", first, true)
			check("studio", fifth, false)
			check("studio", back, true)
			check("desk", back, false)
		})
	}
}
