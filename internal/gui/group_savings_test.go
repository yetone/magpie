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

// A group's card says what its week's calls cost and what they would have
// cost on its priciest member alone: each call's own tokens at both
// prices; a try handed on, a call before the week and one of an unknown
// price are left out, a call of no tokens is none, and a group with one
// priced member has nothing to say.
func TestGroupSavings(t *testing.T) {
	savingsFixture(t)
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/groups/savings", nil))
	var got map[string]groupSaving
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	mix, ok := got["mix"]
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	// cost 1.20 + 0.75, alone 7.50 + 0.75
	if !ok || !near(mix.Cost, 1.95) || !near(mix.Alone, 8.25) || mix.Calls != 2 || mix.Unpriced != 1 || mix.Member != "dear/m-dear" {
		t.Fatalf("mix: %+v (%s)", mix, w.Body)
	}
	// cheap and a free model: one member of a price, nothing to weigh
	if s, ok := got["solo"]; ok {
		t.Fatalf("solo: %+v", s)
	}
	if len(got) != 1 {
		t.Fatalf("%s", w.Body)
	}
}

// savingsFixture: two groups, their members priced, and a week of calls
func savingsFixture(t *testing.T) {
	sandboxHome(t)
	savings.Lock()
	savings.out = nil
	savings.Unlock()
	routingSaved.Lock()
	routingSaved.out = nil
	routingSaved.Unlock()
	routeDear.Lock()
	routeDear.m = nil
	routeDear.Unlock()
	t.Cleanup(func() { routeDear.Lock(); routeDear.m = nil; routeDear.Unlock() })
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"cheap/m-cheap": {Input: new(float64(1)), Output: new(float64(2)), CacheRead: new(float64(0.1)), CacheWrite: new(float64(1.25))},
		"dear/m-dear":   {Input: new(float64(5)), Output: new(float64(25)), CacheRead: new(float64(0.5)), CacheWrite: new(float64(6.25))},
		"free/m-free":   {Input: new(float64(0)), Output: new(float64(0)), CacheRead: new(float64(0)), CacheWrite: new(float64(0))},
	}}); err != nil {
		t.Fatal(err)
	}
	for id, model := range map[string]string{"cheap": "m-cheap", "dear": "m-dear", "free": "m-free", "odd": "m-odd"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{model}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for _, body := range []string{
		`{"id":"mix","name":"Mix","members":["cheap/m-cheap","dear/m-dear","odd/m-odd"]}`,
		`{"id":"solo","name":"Solo","members":["cheap/m-cheap","free/m-free"]}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	now := time.Now()
	for _, r := range []usage.Record{
		// 1M in, 100k out: $1.20 on cheap, $7.50 on dear
		{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 1_000_000, Output: 100_000},
		// the agent's level after the ref: the same group; dear at dear's price
		{Requested: "group/mix:high", Provider: "dear", Model: "m-dear", Input: 100_000, Output: 10_000},
		// a try that failed and handed on: the next one is the call
		{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 5_000_000, HandedOn: true},
		// cancelled before a token: no call (a real week's 499s on a priced
		// member were counted, at $0 both ways)
		{Requested: "group/mix", Provider: "dear", Model: "m-dear", Status: 499},
		// no price known: counted, in neither sum
		{Requested: "group/mix", Provider: "odd", Model: "m-odd", Input: 1_000_000},
		// before the week
		{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 9_000_000, Time: now.AddDate(0, 0, -8)},
		// another group's, and a model asked for by name
		{Requested: "group/solo", Provider: "cheap", Model: "m-cheap", Input: 1_000_000},
		{Requested: "cheap/m-cheap", Provider: "cheap", Model: "m-cheap", Input: 1_000_000},
	} {
		if r.Time.IsZero() {
			r.Time = now.Add(-time.Hour)
		}
		if r.Status == 0 {
			r.Status = 200
		}
		usage.Append(r)
	}
}

// What routing saved over a period sums every group's calls, each against
// its own priciest member, and lays them out by day: every day of the
// period, a day of no call at 0, and for all of it from the first call's
// day; a group with one priced member is in neither sum.
func TestRoutingSaved(t *testing.T) {
	savingsFixture(t)
	mux := http.NewServeMux()
	groupRoutes(mux)
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	now := time.Now()
	for _, c := range []struct {
		q, period   string
		cost, alone float64
		calls, days int
		first       string
	}{
		// the week: as the card's
		{"7d", "7d", 1.95, 8.25, 2, 7, usage.Week.Since(now).Format(time.DateOnly)},
		// 30 days takes in the call of 8 days ago: 9M in, $9 on cheap, $45 on dear
		{"30d", "30d", 10.95, 53.25, 3, 30, usage.Month.Since(now).Format(time.DateOnly)},
		// anything else is 30 days
		{"bogus", "30d", 10.95, 53.25, 3, 30, usage.Month.Since(now).Format(time.DateOnly)},
		// all of it starts at the first call's day
		{"all", "all", 10.95, 53.25, 3, 9, now.AddDate(0, 0, -8).Format(time.DateOnly)},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/groups/saved?period="+c.q, nil))
		var got routingSaving
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
			t.Fatalf("%s: %d %s %v", c.q, w.Code, w.Body, err)
		}
		if got.Period != c.period || !near(got.Cost, c.cost) || !near(got.Alone, c.alone) || got.Calls != c.calls || got.Unpriced != 1 {
			t.Fatalf("%s: %+v", c.q, got)
		}
		if len(got.Groups) != 1 || got.Groups[0].ID != "mix" || got.Groups[0].Name != "Mix" || got.Groups[0].Member != "dear/m-dear" {
			t.Fatalf("%s groups: %+v", c.q, got.Groups)
		}
		if len(got.Days) != c.days || got.Days[0].Day != c.first || got.Days[len(got.Days)-1].Day != now.Format(time.DateOnly) {
			t.Fatalf("%s days: %d %+v", c.q, len(got.Days), got.Days)
		}
		cost, alone := 0.0, 0.0
		for _, d := range got.Days {
			cost += d.Cost
			alone += d.Alone
		}
		if !near(cost, c.cost) || !near(alone, c.alone) {
			t.Fatalf("%s: days sum to %v / %v", c.q, cost, alone)
		}
	}
}

func TestSavingGroupOf(t *testing.T) {
	for req, want := range map[string]string{
		"group/mix":           "mix",
		"group/mix:high":      "mix",
		"group/mix[1m]":       "mix",
		" group/mix:xhigh ":   "mix",
		"cheap/m-cheap":       "",
		"group/":              "",
		"anthropic/claude-x1": "",
	} {
		if id, _ := savingGroupOf(req); id != want {
			t.Errorf("%q: %q, want %q", req, id, want)
		}
	}
}

// Each group's own line is its calls by day, laid on the period's days:
// one group's call is on its day in its line and in no other group's.
func TestRoutingSavedEachGroupByDay(t *testing.T) {
	savingsFixture(t)
	mux := http.NewServeMux()
	groupRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/save", strings.NewReader(`{"id":"duo","name":"Duo","members":["cheap/m-cheap","dear/m-dear"]}`)))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	now := time.Now()
	// 1M in on cheap two days ago: $1 spent, $5 alone
	at := now.AddDate(0, 0, -2)
	usage.Append(usage.Record{Requested: "group/duo", Provider: "cheap", Model: "m-cheap", Input: 1_000_000, Time: at, Status: 200})
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/groups/saved?period=30d", nil))
	var got routingSaving
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}
	if len(got.Groups) != 2 {
		t.Fatalf("groups: %+v", got.Groups)
	}
	day := at.Format(time.DateOnly)
	for _, g := range got.Groups {
		if len(g.Daily) != len(got.Days) {
			t.Fatalf("%s: %d days, the period %d", g.ID, len(g.Daily), len(got.Days))
		}
		cost, alone := 0.0, 0.0
		for i, d := range g.Daily {
			cost += d[0]
			alone += d[1]
			if g.ID == "duo" && got.Days[i].Day != day && (d[0] != 0 || d[1] != 0) {
				t.Fatalf("duo on %s: %v", got.Days[i].Day, d)
			}
			if g.ID == "duo" && got.Days[i].Day == day && (!near(d[0], 1) || !near(d[1], 5)) {
				t.Fatalf("duo's day: %v", d)
			}
		}
		if !near(cost, g.Cost) || !near(alone, g.Alone) {
			t.Fatalf("%s: days sum to %v / %v, the group %v / %v", g.ID, cost, alone, g.Cost, g.Alone)
		}
	}
	// the days' sums are every group's together
	for i, d := range got.Days {
		c, a := got.Groups[0].Daily[i][0]+got.Groups[1].Daily[i][0], got.Groups[0].Daily[i][1]+got.Groups[1].Daily[i][1]
		if !near(c, d.Cost) || !near(a, d.Alone) {
			t.Fatalf("%s: %v / %v, the groups %v / %v", d.Day, d.Cost, d.Alone, c, a)
		}
	}
}

// A route of a group says what its calls would have cost on the group's
// priciest member (Alone), its own tokens at that price, for the stage's
// coin; a route of no group, or of a group with one priced member, and
// one not priced whole say nothing.
func TestRouteAloneOnItsGroupsPriciest(t *testing.T) {
	savingsFixture(t)
	call := gateway.RouteUsage{Provider: "cheap", Model: "m-cheap", Input: 1_000_000, Output: 100_000}
	got := pricedRoutes([]gateway.Route{
		{ID: 1, Model: "group/mix", Time: time.Now(), Usage: []gateway.RouteUsage{call}},
		{ID: 2, Model: "group/mix:high", Time: time.Now(), Usage: []gateway.RouteUsage{call}},
		{ID: 3, Model: "m-cheap", Time: time.Now(), Usage: []gateway.RouteUsage{call}},
		{ID: 4, Model: "group/solo", Time: time.Now(), Usage: []gateway.RouteUsage{call}},
		{ID: 5, Model: "group/mix", Time: time.Now(), Usage: []gateway.RouteUsage{call, {Provider: "odd", Model: "m-odd", Input: 10}}},
	})
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	// cheap: 1 + 0.2; dear: 5 + 2.5
	for _, i := range []int{0, 1} {
		if r := got[i]; !r.Priced || !near(r.Cost, 1.2) || !near(r.Alone, 7.5) {
			t.Fatalf("route %d: %+v", r.ID, r)
		}
	}
	for _, i := range []int{2, 3, 4} {
		if got[i].Alone != 0 {
			t.Fatalf("route %d says %v alone", got[i].ID, got[i].Alone)
		}
	}
	if b, _ := json.Marshal(got[2]); strings.Contains(string(b), `"alone"`) {
		t.Fatalf("a route of no group: %s", b)
	}
}
