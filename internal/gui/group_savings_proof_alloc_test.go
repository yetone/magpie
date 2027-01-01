package gui

import (
	"fmt"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// A group's proof counts a week of calls each minute the groups are
// summed: a call already known makes nothing of its own, neither its
// member's name nor room for the latest calls. It allocated ~4 MB a
// minute in a live magpie.
func TestSavedProofCountsCallsInPlace(t *testing.T) {
	price := &catalog.Price{Input: 1, Output: 2}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	calls := make([]usage.Record, 6000)
	for i := range calls {
		calls[i] = usage.Record{Time: at.Add(time.Duration(i) * time.Second), Provider: "prov-" + fmt.Sprint(i%3),
			Model: "model-" + fmt.Sprint(i%2), Agent: "claude", Input: i, Output: 1}
	}
	var pr *savedProof
	allocs := testenv.AllocsPerRun(3, func() {
		pr = nil
		for _, r := range calls {
			pr = pr.add(r, price, 1, 2)
		}
	})
	// the members (6) and the latest calls' room, a few times over
	if allocs > 40 {
		t.Errorf("%d calls counted in %.0f allocations", len(calls), allocs)
	}
	if len(pr.Members) != 6 {
		t.Fatalf("%d members, want 6", len(pr.Members))
	}
	for _, m := range pr.Members {
		if m.Calls != 1000 || m.Cost != 1000 || m.Alone != 2000 {
			t.Errorf("%s: %d calls, cost %v, alone %v", m.Member, m.Calls, m.Cost, m.Alone)
		}
	}
	pr.latest()
	if len(pr.Recent) != proofRecent {
		t.Fatalf("%d recent calls, want %d", len(pr.Recent), proofRecent)
	}
	for i, c := range pr.Recent {
		r := calls[len(calls)-1-i]
		if !c.Time.Equal(r.Time) || c.Member != r.Provider+"/"+r.Model || c.Input != r.Input {
			t.Errorf("recent %d: %v %s %d, want %v %s/%s %d", i, c.Time, c.Member, c.Input, r.Time, r.Provider, r.Model, r.Input)
		}
	}
	if memberIs("ab/c", "a", "b/c") || !memberIs("a/b/c", "a", "b/c") || memberIs("a/bc", "a/b", "c") {
		t.Error("memberIs reads a name across its slash")
	}
}
