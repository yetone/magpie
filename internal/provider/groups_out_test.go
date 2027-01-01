package provider

import (
	"slices"
	"testing"
)

// GroupsOut (#5827): a model reached through a closed group alone is out,
// at any depth; one the group has at an open place as well is that place's,
// in that place's order, its amounts kept; with nothing closed the list is
// the one given.
func TestGroupsOut(t *testing.T) {
	sandboxHome(t)
	for _, p := range []Provider{{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2", "m3"}}} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []Group{
		{ID: "inner", Name: "Inner", Members: []string{"a/m1", "a/m2"}, Keys: []string{"gk-1"}},
		{ID: "mid", Name: "Mid", Members: []string{"group/inner"}},
		{ID: "outer", Name: "Outer", Members: []string{"group/mid", "a/m3", "a/m2"}},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	models := func(ms []Member) (out []string) {
		for _, m := range ms {
			out = append(out, m.Model)
		}
		return out
	}
	_, ms, ok := FindGroup("group/outer")
	if !ok || !slices.Equal(models(ms), []string{"m1", "m2", "m3"}) {
		t.Fatal(ok, models(ms))
	}
	shut := func(g Group) bool { return len(g.Keys) > 0 }
	out := GroupsOut(ms, shut)
	if !slices.Equal(models(out), []string{"m3", "m2"}) {
		t.Fatal("less the closed group:", models(out))
	}
	for _, m := range out {
		if slices.ContainsFunc(m.Via, shut) || slices.ContainsFunc(m.Also, func(a Member) bool { return slices.ContainsFunc(a.Via, shut) }) {
			t.Errorf("%s still goes through the closed group: %v", m.Model, m.Groups())
		}
	}
	if !slices.Equal(models(ms), []string{"m1", "m2", "m3"}) || len(ms[1].Also) != 1 {
		t.Fatal("the group's own members were written over:", models(ms))
	}
	if same := GroupsOut(ms, func(Group) bool { return false }); len(same) != len(ms) || &same[0] != &ms[0] {
		t.Fatal("with nothing closed the members were copied")
	}
	if none := GroupsOut(ms, func(Group) bool { return true }); !slices.Equal(models(none), []string{"m3", "m2"}) {
		t.Fatal("the outer group's own places were closed:", models(none))
	}
}
