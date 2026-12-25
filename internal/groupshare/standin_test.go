package groupshare

import (
	"context"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A shared "custom/*" the other computer takes from its own provider stays
// so in every version it takes unasked, and what it was taken as goes with
// the group: under a new id, and gone with it.
func TestTakenVersionKeepsTheStandIn(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	home(t)
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Match: []string{"myrelay/*"}, Placed: []string{"myrelay/y", "myrelay/x"}}); err != nil {
		t.Fatal(err)
	}
	m, err := Publish(ctx, "mine", Meta{Title: "My group", Author: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := Token("mine")
	if err != nil {
		t.Fatal(err)
	}

	onAnother(t)
	if err := provider.Delete("myrelay"); err != nil {
		t.Fatal(err)
	}
	for id, models := range map[string][]string{"office": {"x", "y"}, "spare": {"x"}} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "sk-k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Manage(ctx, token, "", func(p Page) (string, error) {
		res, err := provider.ImportShared(p.Group, provider.WithPatterns(p.Group, nil, nil, false), false)
		if err != nil {
			return "", err
		}
		return res.ID, KeepPatterns(res.ID, res.Patterns)
	}); err != nil {
		t.Fatal(err)
	}
	has := func(when string, members ...string) {
		t.Helper()
		if g := groupHere(t, "mine"); !slices.Equal(g.Match, []string{"office/*"}) || !slices.Equal(g.Members, members) {
			t.Fatalf("%s: matches %v, its models %v, want %v", when, g.Match, g.Members, members)
		}
	}
	has("managed", "office/y", "office/x")
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, s, m, func(g *provider.Group) { g.Placed = []string{"custom/x", "custom/y"} })
	hourPast()
	if took, err := TakeNewer(ctx); err != nil || !slices.Equal(took, []string{"mine"}) {
		t.Fatalf("took %v %v", took, err)
	}
	has("the next version", "office/x", "office/y")

	if err := provider.RenameGroup("mine", "ours"); err != nil {
		t.Fatal(err)
	}
	if got := Patterns("ours"); got["custom/*"] != "office/*" || len(Patterns("mine")) != 0 {
		t.Errorf("renamed: %v, and %v under its old id", got, Patterns("mine"))
	}
	if err := provider.DeleteGroup("ours"); err != nil {
		t.Fatal(err)
	}
	if got := Patterns("ours"); len(got) != 0 {
		t.Errorf("deleted: %v", got)
	}
}

// The market counts a pattern as here when it would be taken from a
// provider here, told by the models the group names beside its members;
// one it was imported from has it as the user took it.
func TestListCountsTheStandIn(t *testing.T) {
	home(t)
	s := newSite(t)
	ctx := context.Background()
	m, err := Publish(ctx, "mine", Meta{Title: "My group", Public: true})
	if err != nil {
		t.Fatal(err)
	}
	counts := func(when string, want int) {
		t.Helper()
		g, err := List(ctx, "top", "", 0)
		if err != nil || len(g.Groups) != 1 || g.Groups[0].Here != want || g.Groups[0].Of != 3 {
			t.Fatalf("%s: %+v, %v, want %d of 3", when, g.Groups, err, want)
		}
	}
	counts("nothing named", 2)
	s.named = []string{"custom/x", "custom/y"}
	counts("its models named", 3)
	if err := provider.SaveGroup(provider.Group{ID: "took", Name: "Took", Members: []string{"myrelay/x"}, Match: []string{"custom/*"}}); err != nil {
		t.Fatal(err)
	}
	if err := Imported("took", Page{ID: m.ID, Version: 1, Title: "My group"}, Own{}); err != nil {
		t.Fatal(err)
	}
	if err := KeepPatterns("took", map[string]string{"custom/*": "custom/*"}); err != nil {
		t.Fatal(err)
	}
	counts("left as written when it was imported", 2)
}
