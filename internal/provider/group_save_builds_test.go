package provider

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// Each member of a group being saved is checked against the catalog
// (cleanGroup, decidingMember), and with nothing holding the catalog, as
// in the TUI and the CLI, each check built it again: a group of 40 took
// 40 more builds to save than one of none. A save holds it, so 40 members
// take as many builds as 2, a new group's and an edited one's.
func TestGroupSaveBuildsDontGrowWithMembers(t *testing.T) {
	groupHeldFixture(t)
	defer func(d time.Duration) { heldFor = d }(heldFor)
	heldFor = time.Hour // a loaded machine's pause isn't the bound
	builds := func(g Group) int64 {
		t.Helper()
		Changed()
		before := EntriesBuilt()
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
		return EntriesBuilt() - before
	}
	of := func(id string, n, from int) Group {
		g := Group{ID: id, Name: id, Routing: Ordered}
		for i := range n {
			g.Members = append(g.Members, fmt.Sprintf("p%d/m%d", i%10, from+i/10))
		}
		return g
	}
	small, large := builds(of("small", 2, 0)), builds(of("large", 40, 0))
	if small == 0 {
		t.Fatal("a save built no catalog: the count proves nothing")
	}
	if small != large {
		t.Errorf("a new group of 2 took %d catalog builds, one of 40 took %d", small, large)
	}
	if small, large = builds(of("small", 2, 4)), builds(of("large", 40, 4)); small != large {
		t.Errorf("an edit of a group of 2 took %d catalog builds, of one of 40 %d", small, large)
	}
}

// A caller that saves a group and reads it back at once (the TUI's page,
// "magpie group add" printing what it added, a request that holds the
// catalog itself) is given the group as saved, never the catalog held
// while it was checked.
func TestGroupSavedIsReadBack(t *testing.T) {
	for _, outer := range []bool{false, true} {
		t.Run(fmt.Sprintf("outer hold %v", outer), func(t *testing.T) {
			groupHeldFixture(t)
			defer func(d time.Duration) { heldFor = d }(heldFor)
			heldFor = time.Hour // what is held goes by the write, not by its age
			if outer {
				defer Hold()()
			}
			saved := func(what string, g Group, ref string) {
				t.Helper()
				// what an outer Hold keeps, and a save's own may take up
				Groups()
				Catalog()
				FindGroup(ref)
				if err := SaveGroup(g); err != nil {
					t.Fatal(what, err)
				}
				i := slices.IndexFunc(Groups(), func(x Group) bool { return x.ID == g.ID && !x.Hidden })
				if i < 0 {
					t.Fatalf("%s: Groups has no %s", what, g.ID)
				}
				if got := Groups()[i]; got.Name != g.Name || !slices.Equal(got.Members, g.Members) {
					t.Errorf("%s: Groups gives %s %v, want %s %v", what, got.Name, got.Members, g.Name, g.Members)
				}
				found, ms, ok := FindGroup(GroupPrefix + g.ID)
				if !ok || found.Name != g.Name || len(ms) != len(g.Members) {
					t.Errorf("%s: FindGroup gives %s of %d (%v), want %s of %d", what, found.Name, len(ms), ok, g.Name, len(g.Members))
				}
				es := Catalog()
				if i = slices.IndexFunc(es, func(e Entry) bool { return e.ID == ref }); i < 0 {
					t.Errorf("%s: the catalog has no %s", what, ref)
				} else if es[i].Name != g.Name {
					t.Errorf("%s: the catalog names %s %q, want %q", what, ref, es[i].Name, g.Name)
				}
			}
			g := Group{ID: "fresh", Name: "Fresh", Members: []string{"p0/m2", "p1/m2"}, Routing: Ordered}
			saved("a new group", g, "group/fresh")
			g.Name, g.Members = "Fresher", []string{"p2/m3", "p0/m2", "p1/m2"}
			saved("an edit", g, "group/fresh")
			g.ListedAs = "Fresh-One"
			saved("a listed name", g, "group/Fresh-One")
			if slices.ContainsFunc(Catalog(), func(e Entry) bool { return e.ID == "group/fresh" }) {
				t.Error("the catalog still lists group/fresh beside the name it is listed as")
			}
		})
	}
}
