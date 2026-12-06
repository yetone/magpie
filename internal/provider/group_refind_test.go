package provider

import (
	"slices"
	"strings"
	"testing"
)

// shownGroup is the group of that id as the Routing page lists it.
func shownGroup(t *testing.T, id string) Group {
	t.Helper()
	for _, g := range Groups() {
		if g.ID == id && !g.Hidden {
			return g
		}
	}
	t.Fatalf("no group %s", id)
	return Group{}
}

// A found group the user changed goes back to magpie (chen on Discord):
// it is the group magpie finds now and follows what it finds, its id
// stays, and its history keeps the user's version to go back to.
func TestRefindGroup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}}); err != nil {
			t.Fatal(err)
		}
	}
	found := shownGroup(t, "auto-x")
	if !found.Auto || len(FoundChanged()) != 0 {
		t.Fatalf("found %+v, changed %v", found, FoundChanged())
	}
	if err := SaveGroup(Group{ID: "auto-x", Name: "Mine X", Members: []string{"a/x"}, Routing: Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{Name: "Top", Members: []string{"group/auto-x", "a/y"}}); err != nil {
		t.Fatal(err)
	}
	if g := shownGroup(t, "auto-x"); g.Auto || g.Name != "Mine X" {
		t.Fatalf("changed: %+v", g)
	}
	if got := FoundChanged(); !got["auto-x"] || len(got) != 1 {
		t.Fatalf("changed found groups: %v", got)
	}

	if err := RefindGroup("auto-x"); err != nil {
		t.Fatal(err)
	}
	g := shownGroup(t, "auto-x")
	if !g.Auto || g.Name != found.Name || g.Routing != found.Routing || !slices.Equal(g.Members, found.Members) {
		t.Fatalf("given back %+v, magpie finds %+v", g, found)
	}
	if len(FoundChanged()) != 0 {
		t.Fatalf("still changed: %v", FoundChanged())
	}
	for _, s := range load().Groups {
		if s.ID == "auto-x" {
			t.Fatalf("its record stayed: %+v", s)
		}
	}
	if top := shownGroup(t, "top"); !slices.Contains(top.Members, "group/auto-x") {
		t.Fatalf("Top lost it: %v", top.Members)
	}
	// it follows what magpie finds: a provider serving the model joins it
	if err := Save(Provider{ID: "c", Name: "c", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if g := shownGroup(t, "auto-x"); !g.Auto || !slices.Contains(g.Members, "c/x") {
		t.Fatalf("doesn't follow what magpie finds: %+v", g)
	}
	// once more is nothing: it is magpie's
	if err := RefindGroup("auto-x"); err != nil {
		t.Fatal(err)
	}

	// the history: the user's version, then magpie's found group
	if got := kinds(t, "auto-x"); !slices.Equal(got, []string{"created", "found"}) {
		t.Fatalf("history %v", got)
	}
	vs, _ := GroupHistory("auto-x")
	if mine := vs[0].Group; mine.Name != "Mine X" || !slices.Equal(mine.Members, []string{"a/x"}) {
		t.Fatalf("the user's version: %+v", mine)
	}
	if v := vs[1].Group; v.Name != found.Name || !slices.Equal(v.Members, found.Members) {
		t.Fatalf("the found version: %+v", v)
	}
	// back to the user's version: theirs again, as it was
	if err := RestoreGroup("auto-x", 1); err != nil {
		t.Fatal(err)
	}
	if g := shownGroup(t, "auto-x"); g.Auto || g.Name != "Mine X" || g.Routing != Ordered || !slices.Equal(g.Members, []string{"a/x"}) {
		t.Fatalf("restored the user's version: %+v", g)
	}
	if !FoundChanged()["auto-x"] {
		t.Fatal("restored, not changed")
	}
	// back to the found version: magpie's, not a copy of it
	if err := RestoreGroup("auto-x", 2); err != nil {
		t.Fatal(err)
	}
	if g := shownGroup(t, "auto-x"); !g.Auto || !slices.Contains(g.Members, "c/x") {
		t.Fatalf("restored the found version as the user's: %+v", g)
	}
	if got := kinds(t, "auto-x"); !slices.Equal(got, []string{"created", "found", "restored", "found"}) {
		t.Fatalf("history %v", got)
	}

	// refused: a group the user made, and one magpie doesn't find
	if err := RefindGroup("top"); err == nil {
		t.Fatal("a group of the user's was given to magpie")
	}
	if err := SaveGroup(Group{ID: "auto-y", Name: "Mine Y", Members: []string{"a/y"}}); err != nil {
		t.Fatal(err)
	}
	if err := Delete("b"); err != nil {
		t.Fatal(err)
	}
	if FoundChanged()["auto-y"] {
		t.Fatal("offered for a model magpie no longer finds")
	}
	if err := RefindGroup("auto-y"); err == nil || !strings.Contains(err.Error(), "doesn't find") {
		t.Fatalf("refound a group magpie doesn't find: %v", err)
	}
	if g := shownGroup(t, "auto-y"); g.Name != "Mine Y" {
		t.Fatalf("refused, yet changed: %+v", g)
	}
	// nor while found groups are off
	if err := Save(Provider{ID: "b", Name: "b", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}}); err != nil {
		t.Fatal(err)
	}
	if !FoundChanged()["auto-y"] {
		t.Fatal("not offered once magpie finds it again")
	}
	// Top holds auto-x, which keeps found groups on
	if err := DeleteGroup("top"); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if len(FoundChanged()) != 0 {
		t.Fatalf("offered with found groups off: %v", FoundChanged())
	}
	if err := RefindGroup("auto-y"); err == nil {
		t.Fatal("refound with found groups off")
	}
	if g := shownGroup(t, "auto-y"); g.Name != "Mine Y" {
		t.Fatalf("refused, yet changed: %+v", g)
	}
}
