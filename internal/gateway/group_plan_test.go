package gateway

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/settings"
)

// planTrio saves three keys, one model each, for a group editor's preview
// to plan over.
func planTrio(t *testing.T) {
	t.Helper()
	fresh(t)
	for _, id := range []string{"pa", "pb", "pc"} {
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k-" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
}

func planOrder(p GroupPlan) string {
	var ids []string
	for _, r := range p.Rows {
		ids = append(ids, r.Provider)
	}
	return strings.Join(ids, " ")
}

// A group editor's preview (humorce on Discord) shows the order the next
// request would get, and moves nothing: shown again and again it is the
// same, and the request after it goes where it showed, turn after turn.
func TestGroupPlanIsTheNextRequestsOrder(t *testing.T) {
	planTrio(t)
	s := &Server{}
	for _, routing := range []string{provider.Rotate, provider.Weighted} {
		g := provider.Group{ID: "trio-" + routing, Name: "Trio", Members: []string{"pa/m", "pb/m", "pc/m"}, Routing: routing,
			Weights: map[string]int{"pa/m": 2}}
		routes.Forget(provider.GroupPrefix + g.ID)
		t.Cleanup(func() { routes.Forget(provider.GroupPrefix + g.ID) })
		var firsts []string
		for range 4 {
			shown := PlanGroup(g)
			if again := planOrder(PlanGroup(g)); again != planOrder(shown) {
				t.Fatalf("%s: shown again, %q then %q: the preview moved the turn", routing, planOrder(shown), again)
			}
			cs, _ := s.planGroup(g, provider.MembersOf(g), provider.Chat)
			var went []string
			for _, c := range cs {
				went = append(went, c.p.ID)
			}
			if strings.Join(went, " ") != planOrder(shown) {
				t.Fatalf("%s: shown %q, the request went %q", routing, planOrder(shown), strings.Join(went, " "))
			}
			if shown.Rows[0].Member != shown.Rows[0].Provider+"/m" {
				t.Fatalf("%s: member %q", routing, shown.Rows[0].Member)
			}
			firsts = append(firsts, went[0])
		}
		if routing == provider.Rotate && strings.Join(firsts, " ") != "pa pb pc pa" {
			t.Fatalf("rotate's turns: %v", firsts)
		}
		if routing == provider.Weighted {
			share := map[string]float64{}
			for _, r := range PlanGroup(g).Rows {
				share[r.Member] = r.Share
			}
			if share["pa/m"] != 0.5 || share["pb/m"] != 0.25 || share["pc/m"] != 0.25 {
				t.Fatalf("weight shares 2:1:1: %v", share)
			}
		}
	}
}

// What else decides is said, not made up: the request's length (Small
// context first), the member picked (Manual), a plugin's routing — which
// isn't run for a preview, as it may keep state of its own.
func TestGroupPlanSaysWhatDecides(t *testing.T) {
	planTrio(t)
	members := []string{"pa/m", "pb/m", "pc/m"}

	if got := PlanGroup(provider.Group{ID: "fit", Members: members, Routing: provider.SmallFirst}); got.Depends != "fit" || len(got.Rows) != 3 {
		t.Fatalf("fit: %+v", got)
	}
	got := PlanGroup(provider.Group{ID: "man", Members: members, Routing: provider.Manual, Pick: "pb/m"})
	if got.Depends != "manual" || planOrder(got) != "pb" {
		t.Fatalf("manual: %q %+v", got.Depends, got.Rows)
	}

	asked := 0
	defer routes.Register("planplug/rev", routes.Strategy{Order: func(pool string, seats []routes.Seat) []int {
		asked++
		out := make([]int, len(seats))
		for i := range out {
			out[i] = len(seats) - 1 - i
		}
		return out
	}})()
	got = PlanGroup(provider.Group{ID: "plug", Members: members, Routing: "planplug/rev"})
	if got.Depends != "plugin" || planOrder(got) != "pa pb pc" || asked != 0 {
		t.Fatalf("plugin: %q %q, its strategy asked %d times", got.Depends, planOrder(got), asked)
	}
	if got := PlanGroup(provider.Group{ID: "ord", Members: members, Routing: provider.Ordered}); got.Depends != "" || planOrder(got) != "pa pb pc" {
		t.Fatalf("in order: %+v", got)
	}
}

// Cheapest first shows each member's price, the cheapest first.
func TestGroupPlanCheapest(t *testing.T) {
	planTrio(t)
	f := func(v float64) *float64 { return &v }
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"pa/m": {Input: f(3), Output: f(15), CacheRead: f(0.3), CacheWrite: f(0)},
		"pb/m": {Input: f(0.5), Output: f(1), CacheRead: f(0.05), CacheWrite: f(0)},
		"pc/m": {Input: f(1), Output: f(4), CacheRead: f(0.1), CacheWrite: f(0)},
	}}); err != nil {
		t.Fatal(err)
	}
	got := PlanGroup(provider.Group{ID: "cheap", Members: []string{"pa/m", "pb/m", "pc/m"}, Routing: provider.Cheapest})
	if planOrder(got) != "pb pc pa" {
		t.Fatalf("cheapest: %q", planOrder(got))
	}
	if p := got.Rows[0].Price; p == nil || p.Input != 0.5 || p.Output != 1 {
		t.Fatalf("price: %+v", got.Rows[0].Price)
	}
	if slices.ContainsFunc(got.Rows, func(r PlanRow) bool { return r.Price == nil }) {
		t.Fatalf("a row without its price: %+v", got.Rows)
	}
}

// A group used as a member of another (zysicyj on X: "路由组 · low")
// rests only when all it can use rests: its first channel rate limited,
// the request goes to its next channel, the preview shows that one first
// and the resting one alone as resting, and by weight the group keeps
// its share.
func TestNestedGroupRestsOnlyWhenAllItsChannelsDo(t *testing.T) {
	planTrio(t)
	if err := provider.Save(provider.Provider{ID: "pd", Name: "PD", Key: "k-pd", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "low", Name: "low", Members: []string{"pa/m", "pb/m", "pc/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	restingUntil.Lock()
	restingUntil.m["pa"] = time.Now().Add(9 * time.Hour)
	restingUntil.note["pa"] = Rest{Why: failRate, Status: 429, Key: "pa"}
	restingUntil.Unlock()
	t.Cleanup(func() {
		restingUntil.Lock()
		delete(restingUntil.m, "pa")
		delete(restingUntil.note, "pa")
		restingUntil.Unlock()
	})
	s := &Server{}
	for _, routing := range []string{provider.Ordered, provider.Weighted, provider.Rotate} {
		g := provider.Group{ID: "outer-" + routing, Name: "Outer", Members: []string{"group/low", "pd/m"}, Routing: routing}
		routes.Forget(provider.GroupPrefix + g.ID)
		t.Cleanup(func() { routes.Forget(provider.GroupPrefix + g.ID) })
		shown := PlanGroup(g)
		cs, _ := s.planGroup(g, provider.MembersOf(g), provider.Chat)
		var went []string
		for _, c := range cs {
			went = append(went, c.p.ID)
		}
		if routing == provider.Ordered && (len(went) == 0 || went[0] != "pb") {
			t.Fatalf("%s: low's first channel resting, the request went %v; want its next, pb, first", routing, went)
		}
		if i := slices.Index(went, "pa"); i != len(went)-1 {
			t.Fatalf("%s: the resting channel isn't last: %v", routing, went)
		}
		share := 0.0
		for _, r := range shown.Rows {
			if (r.Rest != nil) != (r.Provider == "pa") {
				t.Fatalf("%s: %s rest %+v: only low's first channel rests", routing, r.Provider, r.Rest)
			}
			if r.Member == "group/low" {
				share = max(share, r.Share)
			}
		}
		if shown.Rows[0].Rest != nil || shown.Rows[0].Paused {
			t.Fatalf("%s: the preview's first row can't take a request: %+v", routing, shown.Rows[0])
		}
		if routing == provider.Weighted && share != 0.5 {
			t.Fatalf("weight: low's share %v with two of its three channels awake; want 0.5", share)
		}
	}
}
