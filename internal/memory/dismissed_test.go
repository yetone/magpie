package memory

import (
	"fmt"
	"slices"
	"testing"
)

// Dismissed gives the newest n texts thrown away, oldest of them first,
// and every one for n <= 0 or more than there are; a memory saved by
// hand and deleted is never among them.
func TestDismissedNewestLast(t *testing.T) {
	fresh(t)
	for i := range 5 {
		text := fmt.Sprintf("Distilled %d.", i)
		m, _, err := Save(Input{Text: &text}, FromInferred, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := Remove(m.ID); err != nil {
			t.Fatal(err)
		}
	}
	own := save(t, "Typed by the user", Preference, Global)
	if err := Remove(own.ID); err != nil {
		t.Fatal(err)
	}
	all := []string{"distilled 0", "distilled 1", "distilled 2", "distilled 3", "distilled 4"}
	for _, n := range []int{0, -1, 5, 9} {
		if got, err := Dismissed(n); err != nil || !slices.Equal(got, all) {
			t.Fatalf("Dismissed(%d) = %q %v", n, got, err)
		}
	}
	if got, err := Dismissed(2); err != nil || !slices.Equal(got, all[3:]) {
		t.Fatalf("Dismissed(2) = %q %v", got, err)
	}
	// a copy: changing it changes nothing kept
	got, _ := Dismissed(0)
	got[0] = "x"
	if again, _ := Dismissed(0); again[0] != "distilled 0" {
		t.Fatalf("%q", again)
	}
}

// DismissedFor gives what was thrown away everyone's and in proj alone,
// newest last, never another project's; Dismissed still has every one,
// for the check that a text isn't proposed again.
func TestDismissedForKeepsProjectsApart(t *testing.T) {
	fresh(t)
	a := &Project{Key: "dir:/a", Name: "a"}
	b := &Project{Key: "dir:/b", Name: "b"}
	throw := func(text string, p *Project) {
		t.Helper()
		scope, kind := Global, Fact
		if p != nil {
			scope = "project:" + p.Key
		}
		m, _, err := Save(Input{Text: &text, Kind: &kind, Scope: &scope}, FromInferred, nil, p)
		if err != nil {
			t.Fatal(err)
		}
		if err := Remove(m.ID); err != nil {
			t.Fatal(err)
		}
	}
	throw("Everyone one", nil)
	throw("A one", a)
	throw("B one", b)
	throw("A two", a)
	throw("Everyone two", nil)
	for _, c := range []struct {
		p    *Project
		n    int
		want []string
	}{
		{a, 0, []string{"everyone one", "a one", "a two", "everyone two"}},
		{b, 0, []string{"everyone one", "b one", "everyone two"}},
		{nil, 0, []string{"everyone one", "everyone two"}},
		{a, 2, []string{"a two", "everyone two"}},
	} {
		got, err := DismissedFor(c.p, c.n)
		slices.Sort(got)
		want := slices.Clone(c.want)
		slices.Sort(want)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("DismissedFor(%v, %d) = %q %v, want %q", c.p, c.n, got, err, c.want)
		}
	}
	if all, _ := Dismissed(0); len(all) != 5 {
		t.Fatalf("Dismissed lost some: %q", all)
	}
}
