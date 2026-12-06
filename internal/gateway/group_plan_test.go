package gateway

import (
	"slices"
	"strings"
	"testing"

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
