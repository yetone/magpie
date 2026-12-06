package tui

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// u on a found group the user changed gives it back to magpie, as the
// GUI's "Restore magpie's auto-discovered group" does (chen on Discord):
// the first press asks, the second gives it back. A group magpie found and
// nobody changed, and a group of the user's, are left alone.
func TestRoutingPageGivesAFoundGroupBack(t *testing.T) {
	home(t)
	for _, id := range []string{"pa", "pb"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Models: []string{"luna", "sol"}, Chat: "http://127.0.0.1:1/v1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "auto-luna", Name: "My Luna", Members: []string{"pa/luna"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"pa/sol"}}); err != nil {
		t.Fatal(err)
	}
	m := press(t, model{w: 160, h: 40}, "3")
	at := func(id string) model {
		t.Helper()
		i := slices.IndexFunc(m.groups, func(g provider.Group) bool { return g.ID == id && !g.Hidden })
		if i < 0 {
			t.Fatalf("no row %s", id)
		}
		m.grow = i
		return m
	}
	// not a changed found group: nothing asked, nothing changed
	for _, id := range []string{"auto-sol", "mine"} {
		m = press(t, at(id), "u", "u")
		if m.flash != "" {
			t.Fatalf("u on %s: %q", id, m.flash)
		}
	}
	if g := group(t, "mine"); g.Name != "Mine" {
		t.Fatalf("mine: %+v", g)
	}

	m = press(t, at("auto-luna"), "u")
	wantFlash(t, m, false, "press u again")
	if g := group(t, "auto-luna"); g.Auto {
		t.Fatalf("given back on the first press: %+v", g)
	}
	// another key between: asked again
	m = press(t, m, "j")
	m = press(t, at("auto-luna"), "u")
	wantFlash(t, m, false, "press u again")
	m = press(t, m, "u")
	wantFlash(t, m, true, "My Luna is magpie's auto-discovered group again")
	if g := group(t, "auto-luna"); !g.Auto || !slices.Equal(g.Members, []string{"pa/luna", "pb/luna"}) {
		t.Fatalf("not magpie's again: %+v", g)
	}
	if len(provider.FoundChanged()) != 0 {
		t.Fatalf("still changed: %v", provider.FoundChanged())
	}
}
