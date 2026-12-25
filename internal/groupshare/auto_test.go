package groupshare

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// elsewhere is another computer of the user's sharing a version of m's
// group: edit of what is there.
func elsewhere(t *testing.T, s *site, m Mine, edit func(g *provider.Group)) {
	t.Helper()
	p, err := Fetch(context.Background(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit(&p.Group.Group)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groups[m.ID]["group"], s.groups[m.ID]["version"] = p.Group, s.groups[m.ID]["version"].(int)+1
}

func hourPast() {
	updates.Lock()
	updates.at = updates.at.AddDate(-1, 0, 0)
	updates.Unlock()
}

func groupHere(t *testing.T, gid string) provider.Group {
	t.Helper()
	all := provider.Groups()
	i := slices.IndexFunc(all, func(g provider.Group) bool { return g.ID == gid })
	if i < 0 {
		t.Fatalf("no group %s", gid)
	}
	return all[i]
}

// A share an older magpie made names the user's own provider in places:
// that is no change of the user's, so its next version is still taken.
func TestTakeNewerOfAnOldShare(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	home(t)
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Match: []string{"myrelay/*"}, Weights: map[string]int{"myrelay/x": 3}}); err != nil {
		t.Fatal(err)
	}
	m, err := Publish(ctx, "mine", Meta{Title: "My group", Author: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	old := func(weight int) func(g *provider.Group) {
		return func(g *provider.Group) { g.Weights = map[string]int{"myrelay/x": weight} }
	}
	elsewhere(t, s, m, old(3))
	s.groups[m.ID]["version"] = 1
	if err := change(func(r *record) { m := r.Mine["mine"]; m.Sum = ""; r.Mine["mine"] = m }); err != nil {
		t.Fatal(err)
	}
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, s, m, old(5))
	hourPast()
	if took, err := TakeNewer(ctx); err != nil || !slices.Equal(took, []string{"mine"}) {
		t.Fatalf("took %v %v", took, err)
	}
	if g := groupHere(t, "mine"); g.Weights["myrelay/x"] != 5 || g.Weights["custom/x"] != 0 {
		t.Errorf("weights %v", g.Weights)
	}
}

// NG_shiyu on X keeps one shared group on two computers. Set to, the one
// takes what the other shares with nobody asked; unless told to it takes
// nothing, and what was changed here waits for the user, nothing lost.
func TestTakeNewerFromAnotherComputer(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, token := shareHere(t)
	take := func(when string, want ...string) {
		t.Helper()
		hourPast()
		took, err := TakeNewer(ctx)
		if err != nil || !slices.Equal(took, want) {
			t.Fatalf("%s: took %v %v, want %v", when, took, err, want)
		}
	}
	members := func(when string, want ...string) {
		t.Helper()
		if got := groupHere(t, "mine").Members; !slices.Equal(got, want) {
			t.Fatalf("%s: members %v, want %v", when, got, want)
		}
	}
	waiting := func(when string, version int) {
		t.Helper()
		if ups, err := Updates(ctx); err != nil || ups["mine"].Version != version {
			t.Fatalf("%s: Updates %+v %v, want version %d told of", when, ups, err, version)
		}
	}

	// off unless the user set it
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/y", "custom/x"} })
	take("never set")
	members("never set", "myrelay/x", "myrelay/y")
	waiting("never set", 2)

	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	take("set", "mine")
	members("set", "myrelay/y", "myrelay/x")
	waiting("set", 0)
	if got := Shared()["mine"]; got.Version != 2 || !got.Auto {
		t.Fatalf("after taking: %+v", got)
	}
	take("nothing newer")

	// changed here meanwhile: both stay for the user to look at
	setGroup(t, "mine", "myrelay/x")
	elsewhere(t, s, m, func(g *provider.Group) { g.Routing = provider.Ordered })
	take("changed here")
	members("changed here", "myrelay/x")
	waiting("changed here", 3)
	var newer *NewerError
	if _, err := Publish(ctx, "mine", Meta{Title: "My group"}); !errors.As(err, &newer) || newer.Version != 3 {
		t.Fatalf("sharing over it unseen: %v", err)
	}
	// the user puts theirs over it: unchanged since, the next is taken
	if _, err := PublishOver(ctx, "mine", Meta{Title: "My group"}, 3); err != nil {
		t.Fatal(err)
	}
	if !Shared()["mine"].Auto {
		t.Fatal("sharing a version set it back")
	}
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/x", "custom/y"} })
	take("shared from here, then there", "mine")
	members("shared from here, then there", "myrelay/x", "myrelay/y")

	// a model this computer hasn't is for the user to see
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/x", "custom/none"} })
	take("a model not here")
	members("a model not here", "myrelay/x", "myrelay/y")
	waiting("a model not here", 6)
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/x", "openrouter/vendor/z"} })
	take("a provider not here")
	members("a provider not here", "myrelay/x", "myrelay/y")
	waiting("a provider not here", 7)

	if err := SetAuto(ctx, "mine", false); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/x"} })
	take("off again")
	members("off again", "myrelay/x", "myrelay/y")

	// the token went in no address and no text
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asked {
		if strings.Contains(a, token) {
			t.Fatal("the token is in an address")
		}
	}
}

// A group imported from someone else is reviewed, always: there is nothing
// to set, whatever shared-groups.json holds.
func TestTakeNewerIsForOnesOwnShares(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, _ := shareHere(t)
	onAnother(t)
	p, err := Fetch(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	gid, err := adding(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := Imported(gid, p, Own{}); err != nil {
		t.Fatal(err)
	}
	if err := SetAuto(ctx, gid, true); err == nil {
		t.Fatal("set for a group of someone else's")
	}
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/y"} })
	hourPast()
	took, err := TakeNewer(ctx)
	if err != nil || len(took) != 0 {
		t.Fatalf("took %v %v", took, err)
	}
	if ups, _ := Updates(ctx); ups[gid].Version != 2 || ups[gid].Own {
		t.Fatalf("Updates %+v", ups)
	}
}

// A share made before magpie kept what it shared (Mine.Sum) is read once
// when the user sets it; a group changed since waits for them.
func TestSetAutoOnAnOlderShare(t *testing.T) {
	for _, changed := range []bool{false, true} {
		s := newSite(t)
		ctx := context.Background()
		m, _ := shareHere(t)
		if err := change(func(r *record) {
			o := r.Mine["mine"]
			o.Sum = ""
			r.Mine["mine"] = o
		}); err != nil {
			t.Fatal(err)
		}
		if changed {
			setGroup(t, "mine", "myrelay/y")
		}
		if err := SetAuto(ctx, "mine", true); err != nil {
			t.Fatal(err)
		}
		elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/y", "custom/x"} })
		hourPast()
		took, err := TakeNewer(ctx)
		if err != nil || (len(took) == 0) != changed {
			t.Fatalf("changed here %v: took %v %v", changed, took, err)
		}
	}
}

// An editor open while a version was taken saves the group without it: the
// next update from here is told of that version, never sent over it.
func TestSavedFromAnOlderVersion(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, _ := shareHere(t)
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	elsewhere(t, s, m, func(g *provider.Group) { g.Members = []string{"custom/y", "custom/x"} })
	hourPast()
	if took, err := TakeNewer(ctx); err != nil || len(took) != 1 {
		t.Fatalf("took %v %v", took, err)
	}
	setGroup(t, "mine", "myrelay/x") // of version 1
	if err := Behind("mine", 1); err != nil {
		t.Fatal(err)
	}
	var newer *NewerError
	if _, err := Publish(ctx, "mine", Meta{Title: "My group"}); !errors.As(err, &newer) || newer.Version != 2 {
		t.Fatalf("Publish: %v", err)
	}
	if ups, _ := Updates(ctx); ups["mine"].Version != 2 {
		t.Fatalf("Updates %+v", ups)
	}
	hourPast()
	if took, err := TakeNewer(ctx); err != nil || len(took) != 0 {
		t.Fatalf("taken over the user's own: %v %v", took, err)
	}
	// an editor of the version it is at changes nothing
	if err := Behind("mine", 2); err != nil || Shared()["mine"].Version != 1 {
		t.Fatalf("%+v %v", Shared()["mine"], err)
	}
}

// With none set to, usemagpie.ai isn't asked on their account.
func TestTakeNewerAsksNothingWhenNoneIsSet(t *testing.T) {
	s := newSite(t)
	shareHere(t)
	s.seen = func(r *http.Request) { t.Errorf("asked %s %s", r.Method, r.URL.Path) }
	hourPast()
	if took, err := TakeNewer(context.Background()); err != nil || len(took) != 0 {
		t.Fatalf("took %v %v", took, err)
	}
}
