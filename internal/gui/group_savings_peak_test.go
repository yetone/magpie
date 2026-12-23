package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// A member billed double in its peak hours (OpenCode Go's DeepSeek models)
// is what a call made then is weighed against when it costs more than the
// group's priciest member does at that hour: weighed against the priciest
// by its list price at every hour, a group with most of its calls on such
// a member was said to cost more than its priciest one alone, and what
// routing saved over the month was below zero (chen on Discord, 12-23:
// -$1.57, only opencode-go/deepseek-v4.1-flash above its Alone).
func TestSavingsWeighEachCallAtItsHour(t *testing.T) {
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
	price := func(in, out float64) settings.ModelPrice {
		return settings.ModelPrice{Input: new(in), Output: new(out), CacheRead: new(in / 10), CacheWrite: new(in)}
	}
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"go/deepseek-v4.1-flash":   price(0.15, 0.6),
		"flat/deepseek-v4.1-flash": price(0.15, 0.6),
		"mid/m-mid":                price(0.2, 0.8),
		"top/m-top":                price(5, 25),
	}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []provider.Provider{
		// told by its API's address; nothing here asks it
		{ID: "go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"deepseek-v4.1-flash"}},
		{ID: "flat", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-v4.1-flash"}},
		{ID: "mid", Chat: "http://127.0.0.1:1/v1", Models: []string{"m-mid"}},
		{ID: "top", Chat: "http://127.0.0.1:1/v1", Models: []string{"m-top"}},
	} {
		p.Name, p.Key = p.ID, "k"+p.ID
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	const goFlash, flash, mid, top = "go/deepseek-v4.1-flash", "flat/deepseek-v4.1-flash", "mid/m-mid", "top/m-top"
	for id, ms := range map[string][]string{"tie": {flash, goFlash}, "over": {mid, goFlash}, "far": {goFlash, top}} {
		b, _ := json.Marshal(map[string]any{"id": id, "name": id, "members": ms})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(string(b))))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
	// a Thursday; the calls are Wednesday's, at 10:30 in Beijing (peak) and
	// at 20:30 (not)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	peak, off := time.Date(2026, 12, 16, 2, 30, 0, 0, time.UTC), time.Date(2026, 12, 16, 12, 30, 0, 0, time.UTC)
	// 1M in and 100K out: $0.21 on the DeepSeek models, $0.42 on go's in
	// its peak hours, $0.28 on mid, $7.50 on top
	type call struct {
		member      string
		at          time.Time
		cost, alone float64
	}
	cases := map[string]struct {
		dearest   string
		calls     []call
		peakCalls int
	}{
		// two at one list price: the one with peak hours is the priciest
		"tie": {goFlash, []call{{goFlash, peak, 0.42, 0.42}, {flash, peak, 0.21, 0.42}, {flash, off, 0.21, 0.21}, {goFlash, off, 0.21, 0.21}}, 2},
		// the priciest by its list price, but in go's peak hours
		"over": {mid, []call{{goFlash, peak, 0.42, 0.42}, {mid, peak, 0.28, 0.42}, {goFlash, off, 0.21, 0.28}, {mid, off, 0.28, 0.28}}, 2},
		// priciest at every hour: weighed against as before
		"far": {top, []call{{goFlash, peak, 0.42, 7.5}, {goFlash, off, 0.21, 7.5}, {top, peak, 7.5, 7.5}}, 1},
	}
	cost, alone := 0.0, 0.0
	var routes []gateway.Route
	var wants []call
	for id, c := range cases {
		for _, k := range c.calls {
			pid, model, _ := strings.Cut(k.member, "/")
			usage.Append(usage.Record{Requested: "group/" + id, Provider: pid, Model: model, Input: 1_000_000, Output: 100_000, Time: k.at, Status: 200})
			cost += k.cost
			alone += k.alone
			routes = append(routes, gateway.Route{ID: int64(len(routes) + 1), Model: "group/" + id, Time: k.at,
				Usage: []gateway.RouteUsage{{Provider: pid, Model: model, Input: 1_000_000, Output: 100_000}}})
			wants = append(wants, k)
		}
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	month := routingSavings(now, usage.Month)
	if month.Calls != 11 || !near(month.Cost, cost) || !near(month.Alone, alone) {
		t.Errorf("the month: %d calls, %v instead of %v; want 11, %v instead of %v", month.Calls, month.Cost, month.Alone, cost, alone)
	}
	week := groupSavings(now)
	for id, c := range cases {
		want := groupSaving{Member: c.dearest, Calls: len(c.calls)}
		for _, k := range c.calls {
			want.Cost += k.cost
			want.Alone += k.alone
		}
		if s := week[id]; s.Member != want.Member || s.Calls != want.Calls || !near(s.Cost, want.Cost) || !near(s.Alone, want.Alone) {
			t.Errorf("%s's week: %+v, want %+v", id, s, want)
		}
		pr, ok := savedProofOf(now, usage.Month, id)
		if !ok || pr.Member != c.dearest || !near(pr.Cost, want.Cost) || !near(pr.Alone, want.Alone) {
			t.Errorf("%s's evidence: %v %+v, want %+v", id, ok, pr.groupSaving, want)
			continue
		}
		// and it says which calls were billed at twice the prices it lists
		if pr.PeakCalls != c.peakCalls || len(pr.PeakMembers) != 1 || pr.PeakMembers[0] != (peakMember{goFlash, "deepseek-v4.1-flash", "go"}) {
			t.Errorf("%s's evidence: %d calls in peak hours of %+v, want %d of %s", id, pr.PeakCalls, pr.PeakMembers, c.peakCalls, goFlash)
		}
	}
	// each routed request on the Routing page is weighed the same
	for i, r := range pricedRoutes(routes) {
		if !near(r.Cost, wants[i].cost) || !near(r.Alone, wants[i].alone) {
			t.Errorf("%s on %s at %s: %v instead of %v, want %v instead of %v", routes[i].Model, wants[i].member, wants[i].at.Format("15:04"), r.Cost, r.Alone, wants[i].cost, wants[i].alone)
		}
	}
}
