package skillscan

import (
	"fmt"
	"slices"
	"testing"
)

// Two reports as one list warnings first, say last what wasn't read, and
// count what one report has no room for; neither of the two is changed.
func TestReportWithAnother(t *testing.T) {
	f := func(level, file string) Finding { return Finding{Kind: Network, Level: level, File: file} }
	gone := func(level, file string) Finding { return Finding{Kind: Unread, Level: level, File: file} }
	had := &Report{Findings: []Finding{f(Warn, "a"), gone(Warn, "b"), f(Note, "c"), gone(Note, "d")}, More: 2}
	was := slices.Clone(had.Findings)
	got := had.With(&Report{Findings: []Finding{f(Warn, "x"), f(Note, "y")}, More: 1})
	want := []Finding{f(Warn, "a"), f(Warn, "x"), gone(Warn, "b"), f(Note, "c"), f(Note, "y"), gone(Note, "d")}
	if !slices.Equal(got.Findings, want) || got.More != 3 {
		t.Errorf("%+v", got)
	}
	if !slices.Equal(had.Findings, was) || had.More != 2 {
		t.Errorf("the first is changed: %+v", had)
	}
	if same := had.With(&Report{}); same != had {
		t.Error("nothing more makes another report")
	}
	var many []Finding
	for i := range perSkill {
		many = append(many, f(Note, fmt.Sprint(i)))
	}
	full := (&Report{Findings: many}).With(&Report{Findings: []Finding{f(Warn, "x")}})
	if len(full.Findings) != perSkill || full.More != 1 || full.Findings[0].File != "x" {
		t.Errorf("%d listed, %d more, first %+v", len(full.Findings), full.More, full.Findings[0])
	}
	if few := full.First(3); len(few.Findings) != 3 || few.More != perSkill-2 || few.Warns() != 1 || len(full.Findings) != perSkill {
		t.Errorf("%+v", few)
	}
}
