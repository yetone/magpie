package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// savingsHome is a home with a provider and model for each priced ref, and
// nothing kept of another test's savings; save makes a group or changes it.
func savingsHome(t *testing.T, prices map[string]settings.ModelPrice) (save func(id string, members ...string)) {
	t.Helper()
	sandboxHome(t)
	fresh := func() {
		savings.Lock()
		savings.out = nil
		savings.Unlock()
		routingSaved.Lock()
		routingSaved.out = nil
		routingSaved.Unlock()
		routeDear.Lock()
		routeDear.m = nil
		routeDear.Unlock()
	}
	fresh()
	t.Cleanup(fresh)
	if err := settings.Save(settings.Settings{ModelPrices: prices}); err != nil {
		t.Fatal(err)
	}
	for ref := range prices {
		id, model, _ := strings.Cut(ref, "/")
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{model}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	return func(id string, members ...string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"id": id, "name": id, "members": members})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(string(b))))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
}

func listPrice(in, out, cacheRead float64, tiers ...catalog.Tier) settings.ModelPrice {
	return settings.ModelPrice{Input: new(in), Output: new(out), CacheRead: new(cacheRead), CacheWrite: new(in), Tiers: tiers}
}

func nearly(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// A dear model taken out of a group since is weighed at its own price for
// the calls it answered: weighed against the cheaper member left, each was
// a loss, and all time said less was saved than the last 30 days (iTialx
// on X, 12-24: $80.97 against $282.76).
func TestSavingsOfADearMemberThatLeft(t *testing.T) {
	save := savingsHome(t, map[string]settings.ModelPrice{
		"cheap/m-cheap": listPrice(1, 2, 0.1), "mid/m-mid": listPrice(5, 25, 0.5), "gone/m-gone": listPrice(15, 75, 1.5)})
	save("mix", "cheap/m-cheap", "mid/m-mid", "gone/m-gone")
	save("mix", "cheap/m-cheap", "mid/m-mid")
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	// 1M in and 100K out: $1.20 on cheap, $7.50 on mid, $22.50 on gone
	routes := []gateway.Route{}
	call := func(back int, pid, model string) {
		at := now.AddDate(0, 0, -back)
		usage.Append(usage.Record{Requested: "group/mix", Provider: pid, Model: model, Input: 1_000_000, Output: 100_000, Time: at, Status: 200})
		routes = append(routes, gateway.Route{ID: int64(len(routes) + 1), Model: "group/mix", Time: at,
			Usage: []gateway.RouteUsage{{Provider: pid, Model: model, Input: 1_000_000, Output: 100_000}}})
	}
	call(40, "gone", "m-gone")
	call(40, "gone", "m-gone")
	call(20, "gone", "m-gone")
	call(20, "cheap", "m-cheap")
	call(3, "gone", "m-gone")
	call(3, "cheap", "m-cheap")
	call(2, "mid", "m-mid")
	for _, c := range []struct {
		p           usage.Period
		cost, alone float64
		own         int
	}{
		{usage.Week, 22.5 + 1.2 + 7.5, 22.5 + 7.5 + 7.5, 1},
		{usage.Month, 2*22.5 + 2*1.2 + 7.5, 2*22.5 + 3*7.5, 2},
		{usage.All, 4*22.5 + 2*1.2 + 7.5, 4*22.5 + 3*7.5, 4},
	} {
		s := routingSavings(now, c.p)
		if !nearly(s.Cost, c.cost) || !nearly(s.Alone, c.alone) || s.MoreCalls != 0 {
			t.Errorf("%s: %v instead of %v, %d cost more; want %v instead of %v, none", c.p, s.Cost, s.Alone, s.MoreCalls, c.cost, c.alone)
		}
		for _, d := range s.Days {
			if d.Cost > d.Alone+1e-9 {
				t.Errorf("%s: %s cost %v instead of %v", c.p, d.Day, d.Cost, d.Alone)
			}
		}
		pr, ok := savedProofOf(now, c.p, "mix")
		if !ok || pr.Member != "mid/m-mid" || pr.Own != c.own || !nearly(pr.Cost, c.cost) || !nearly(pr.Alone, c.alone) {
			t.Errorf("%s's evidence: %v %+v, want %d calls at their own price", c.p, ok, pr.groupSaving, c.own)
		}
		for _, m := range pr.Members {
			if m.Member == "gone/m-gone" && !nearly(m.Cost, m.Alone) {
				t.Errorf("%s's evidence: gone %v instead of %v", c.p, m.Cost, m.Alone)
			}
		}
	}
	if month, all := routingSavings(now, usage.Month), routingSavings(now, usage.All); all.Alone-all.Cost < month.Alone-month.Cost-1e-9 {
		t.Errorf("all time saved %v, less than the month's %v", all.Alone-all.Cost, month.Alone-month.Cost)
	}
	if s := groupSavings(now)["mix"]; !nearly(s.Alone, 37.5) || s.Own != 1 {
		t.Errorf("the card's week: %+v", s)
	}
	// each request on the Routing page is weighed the same
	want := map[string]float64{"gone": 22.5, "cheap": 7.5, "mid": 7.5}
	for i, r := range pricedRoutes(routes) {
		if pid := routes[i].Usage[0].Provider; !nearly(r.Alone, want[pid]) {
			t.Errorf("a route on %s: %v instead of %v, want %v", pid, r.Cost, r.Alone, want[pid])
		}
	}
}

// A call past a price step that puts its model above the group's priciest
// member is weighed at its own price, and one under it as before.
func TestSavingsPastAPriceStep(t *testing.T) {
	save := savingsHome(t, map[string]settings.ModelPrice{
		"step/m-step": listPrice(2, 10, 0.2, catalog.Tier{Above: 200_000, Input: 8, Output: 30, CacheRead: 0.8, CacheWrite: 8}),
		"flat/m-flat": listPrice(5, 25, 0.5)})
	save("mix", "step/m-step", "flat/m-flat")
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	usage.Append(usage.Record{Requested: "group/mix", Provider: "step", Model: "m-step", Input: 300_000, Output: 10_000, Time: now.Add(-time.Hour), Status: 200})
	// 180K in: under the step, but over it with what it read from the cache
	usage.Append(usage.Record{Requested: "group/mix", Provider: "step", Model: "m-step", Input: 180_000, CacheRead: 40_000, Output: 10_000, Time: now.Add(-time.Hour), Status: 200})
	usage.Append(usage.Record{Requested: "group/mix", Provider: "step", Model: "m-step", Input: 100_000, Output: 10_000, Time: now.Add(-time.Hour), Status: 200})
	over := (0.3*8 + 0.01*30) + (0.18*8 + 0.04*0.8 + 0.01*30)
	pr, ok := savedProofOf(now, usage.Month, "mix")
	if !ok || pr.Member != "flat/m-flat" || pr.Own != 2 || pr.MoreCalls != 0 || !nearly(pr.Cost, over+0.3) || !nearly(pr.Alone, over+0.75) {
		t.Errorf("%v %+v, want 2 calls at their own price, %v instead of %v", ok, pr.groupSaving, over+0.3, over+0.75)
	}
}

// A group whose members and prices never changed keeps its figure, a loss
// too: kimi-k3 is the cheaper of the two by its list price but reads its
// cache at a higher one, so a long turn costs more on it than on
// claude-opus-5-6, and the evidence, the period and the day say so rather
// than a saving nobody made.
func TestSavingsLostToCachedInput(t *testing.T) {
	save := savingsHome(t, map[string]settings.ModelPrice{
		"a/claude-opus-5-6": listPrice(4, 20, 0.2), "m/kimi-k3": listPrice(3, 15, 0.3), "z/glm-5.4": listPrice(1.4, 4.4, 0.26), "i/m-in": listPrice(6, 10, 0.1)})
	save("kimi", "a/claude-opus-5-6", "m/kimi-k3")
	save("glm", "a/claude-opus-5-6", "z/glm-5.4")
	save("in", "a/claude-opus-5-6", "i/m-in")
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	day := func(back int) time.Time { return now.AddDate(0, 0, -back) }
	turns := func(group, pid, model string, at time.Time) {
		for _, c := range []struct{ cached, in, out int }{{30_000, 2000, 900}, {90_000, 2500, 600}, {180_000, 1500, 350}} {
			for range 100 {
				usage.Append(usage.Record{Requested: "group/" + group, Provider: pid, Model: model, CacheRead: c.cached, Input: c.in, Output: c.out, Time: at, Status: 200})
			}
		}
	}
	turns("kimi", "m", "kimi-k3", day(3))
	turns("glm", "z", "glm-5.4", day(2))
	usage.Append(usage.Record{Requested: "group/in", Provider: "i", Model: "m-in", Input: 1_000_000, Output: 10_000, Time: day(1), Status: 200})
	for _, c := range []struct {
		group       string
		cost, alone float64
		dearerCalls
	}{
		{"kimi", 13.575, 12.1, dearerCalls{MoreCalls: 200, More: 1.825}},
		{"glm", 9.454, 12.1, dearerCalls{MoreCalls: 100, More: 0.144}},
		// a higher input price under a lower output one: not the cache
		{"in", 6.1, 4.2, dearerCalls{MoreCalls: 1, More: 1.9, MoreInput: true}},
	} {
		pr, ok := savedProofOf(now, usage.Week, c.group)
		if !ok {
			t.Fatalf("%s: no evidence", c.group)
		}
		if pr.Member != "a/claude-opus-5-6" || pr.Own != 0 || !nearly(pr.Cost, c.cost) || !nearly(pr.Alone, c.alone) {
			t.Errorf("%s: %+v, want %v instead of %v", c.group, pr.groupSaving, c.cost, c.alone)
		}
		if pr.MoreCalls != c.MoreCalls || !nearly(pr.More, c.More) || pr.MoreInput != c.MoreInput {
			t.Errorf("%s's evidence: %+v cost more, want %+v", c.group, pr.dearerCalls, c.dearerCalls)
		}
		// under the names proof.js and saved.js read
		var js struct {
			MoreCalls int
			More      float64
			MoreInput bool
		}
		if b, err := json.Marshal(pr); err != nil || json.Unmarshal(b, &js) != nil || js.MoreCalls != c.MoreCalls || !nearly(js.More, c.More) || js.MoreInput != c.MoreInput {
			t.Errorf("%s's evidence as JSON: %+v %v", c.group, js, err)
		}
	}
	s := routingSavings(now, usage.Week)
	if s.MoreCalls != 301 || !nearly(s.More, 1.825+0.144+1.9) || !s.MoreInput {
		t.Errorf("the week: %+v cost more", s.dearerCalls)
	}
	days := map[string]daySaved{}
	for _, d := range s.Days {
		days[d.Day] = d
	}
	if d := days["2026-12-14"]; !nearly(d.Cost-d.Alone, 1.475) || d.Input {
		t.Errorf("kimi's day: %+v, want $1.475 more, for its cached input alone", d)
	}
	if d := days["2026-12-16"]; !nearly(d.Cost-d.Alone, 1.9) || !d.Input {
		t.Errorf("m-in's day: %+v, want $1.90 more, for its input", d)
	}
}
