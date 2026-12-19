package usage

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestPassedBackfill(t *testing.T) {
	for _, mode := range []string{"keep", "disk", "multiple", "empty", "same-signature"} {
		t.Run(mode, func(t *testing.T) {
			settleHome(t)
			noon := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
			d := SharedDay{Computer: "abcdef12", Name: "studio.local", Served: []string{"served"}}
			keep := func() {
				t.Helper()
				if err := KeepShared(d); err != nil {
					t.Fatal(err)
				}
			}
			days := 1
			if mode == "multiple" {
				days = 3
			}
			for i := days; i > 0; i-- {
				d.Day = noon.AddDate(0, 0, -i).Format(time.DateOnly)
				keep()
			}
			d.Day = noon.Format(time.DateOnly)
			if mode != "empty" {
				d.Calls = []SharedCall{{Record: Record{Time: noon.Add(time.Hour)}}}
			}
			keep()
			passed := func() bool { return readCleared().passedOn(&Record{Via: "studio", Time: noon}) }
			if passed() {
				t.Fatal("no call at noon yet")
			}
			d.Calls = append(d.Calls, SharedCall{Record: Record{Time: noon}})
			if mode == "same-signature" {
				path := sharedFile(d.Computer, d.Day)
				before, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				d.Calls = d.Calls[1:]
				keep()
				if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
			} else if mode == "keep" {
				keep()
			} else {
				b, err := json.Marshal(d)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(sharedFile(d.Computer, d.Day), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			warm := passed()
			passedAs.Store(nil)
			if cold := passed(); !warm || !cold {
				t.Errorf("after backfill: warm=%t cold=%t, want both true", warm, cold)
			}
		})
	}
}
