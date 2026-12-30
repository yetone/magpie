package memory

import (
	"os"
	"testing"
)

func TestActivityBetween(t *testing.T) {
	at := fresh(t)
	const first, last = "2026-01-01", "2026-12-31"
	if d, err := ActivityBetween(first, last); err != nil || len(d) != 0 {
		t.Fatalf("before the first count: %+v, %v", d, err)
	}
	save(t, "Build with pnpm", Preference, Global)
	save(t, "Build with pnpm", Preference, Global)
	*at = at.AddDate(0, 0, 2)
	Search(Query{Text: "pnpm"})
	d, err := ActivityBetween(first, last)
	if err != nil || len(d) != 3 || d[0].Date != "2026-11-09" || d[0].Created[FromAgent] != 1 || d[0].Updated != 1 || !d[1].Recorded || d[2].Searches != 1 || d[2].Recalled != 1 {
		t.Fatalf("days with retained counters only: %+v, %v", d, err)
	}
	if older, _ := ActivityBetween(first, "2026-11-08"); len(older) != 0 {
		t.Error("a day before counters began was backfilled")
	}
	*at = at.AddDate(0, 0, keepDays)
	if d, err := ActivityBetween(first, last); err != nil || len(d) == 0 || d[0].Date != "2026-11-12" {
		t.Errorf("expired day retained: %v", err)
	}
	if err := os.WriteFile(statsPath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if d, err := ActivityBetween(first, last); err == nil || len(d) != 0 {
		t.Error("unreadable memory counters are not zero")
	}
}
