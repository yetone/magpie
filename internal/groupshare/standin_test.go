package groupshare

import (
	"context"
	"maps"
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
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Match: []string{"myrelay/*"}, Routing: provider.Weighted, Weights: map[string]int{"myrelay/y": 3, "myrelay/x": 2}}); err != nil {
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
	has := func(when string, y int) {
		t.Helper()
		want := map[string]int{"office/y": y, "office/x": 2}
		if g := groupHere(t, "mine"); !slices.Equal(g.Match, []string{"office/*"}) || !maps.Equal(g.Weights, want) {
			t.Fatalf("%s: matches %v, its weights %v, want %v", when, g.Match, g.Weights, want)
		}
	}
	has("managed", 3)
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, s, m, func(g *provider.Group) { g.Weights = map[string]int{"custom/y": 5, "custom/x": 2} })
	hourPast()
	if took, err := TakeNewer(ctx); err != nil || !slices.Equal(took, []string{"mine"}) {
		t.Fatalf("took %v %v", took, err)
	}
	has("the next version", 5)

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
