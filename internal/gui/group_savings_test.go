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
func savingsFixture(t *testing.T) { savingsFixtureAt(t, time.Now()) }

// savingsFixtureAt is savingsFixture with its calls stamped from now, for a
// test that holds its clock (TestSavedReadAgainOnlyOnChange)
func savingsFixtureAt(t *testing.T, now time.Time) {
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

// A group's evidence adds up to its row: each member that answered a
// call, with its calls, tokens and what they cost at its own price and at
// the priciest member's, which is named with its prices; the calls of no
// known price are counted apart, in neither sum; and the latest calls are
// listed, the newest first, at most proofRecent of them.
func TestRoutingSavedProof(t *testing.T) {
	savingsFixture(t)
	mux := http.NewServeMux()
	groupRoutes(mux)
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	get := func(path string, v any) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatalf("%s: %s %v", path, w.Body, err)
			}
		}
		return w.Code
	}
	type member struct {
		calls, unpriced int
		in, out         int
		cost, alone     float64
		priced          bool
	}
	for _, c := range []struct {
		period  string
		members map[string]member
		recent  int
	}{
		{"7d", map[string]member{
			"cheap/m-cheap": {1, 0, 1_000_000, 100_000, 1.2, 7.5, true},
			"dear/m-dear":   {1, 0, 100_000, 10_000, 0.75, 0.75, true},
			"odd/m-odd":     {0, 1, 0, 0, 0, 0, false},
		}, 3},
		// and the call of 8 days ago, 9M in on cheap: $9, $45 on dear
		{"30d", map[string]member{
			"cheap/m-cheap": {2, 0, 10_000_000, 100_000, 10.2, 52.5, true},
			"dear/m-dear":   {1, 0, 100_000, 10_000, 0.75, 0.75, true},
			"odd/m-odd":     {0, 1, 0, 0, 0, 0, false},
		}, 4},
	} {
		var row routingSaving
		if code := get("/api/groups/saved?period="+c.period, &row); code != 200 || len(row.Groups) != 1 {
			t.Fatalf("%s: %d %+v", c.period, code, row)
		}
		var pr savedProof
		if code := get("/api/groups/saved/proof?group=mix&period="+c.period, &pr); code != 200 {
			t.Fatalf("%s: %d", c.period, code)
		}
		g := row.Groups[0]
		if pr.ID != "mix" || pr.Name != "Mix" || pr.Period != c.period || pr.Cost != g.Cost || pr.Alone != g.Alone || pr.Calls != g.Calls || pr.Unpriced != g.Unpriced {
			t.Fatalf("%s: the proof %+v, the row %+v", c.period, pr, g)
		}
		if pr.Member != "dear/m-dear" || pr.MemberName != "m-dear" || pr.MemberProvider != "dear" || pr.Price != (proofPrice{Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25, CacheWrite1h: 6.25}) {
			t.Fatalf("%s: the priciest %q %q %q %+v", c.period, pr.Member, pr.MemberName, pr.MemberProvider, pr.Price)
		}
		cost, alone, calls, unpriced := 0.0, 0.0, 0, 0
		for _, m := range pr.Members {
			want, ok := c.members[m.Member]
			if !ok || m.Calls != want.calls || m.Unpriced != want.unpriced || m.Input != want.in || m.Output != want.out ||
				!near(m.Cost, want.cost) || !near(m.Alone, want.alone) || (m.Price != nil) != want.priced {
				t.Fatalf("%s: %+v, want %+v", c.period, m, want)
			}
			cost += m.Cost
			alone += m.Alone
			calls += m.Calls
			unpriced += m.Unpriced
		}
		if len(pr.Members) != len(c.members) || pr.Members[0].Member != "cheap/m-cheap" {
			t.Fatalf("%s: members %+v", c.period, pr.Members)
		}
		// the evidence adds up to the row's figure
		if !near(cost, g.Cost) || !near(alone, g.Alone) || calls != g.Calls || unpriced != g.Unpriced {
			t.Fatalf("%s: members sum to %v / %v, %d calls, %d unpriced; the row %+v", c.period, cost, alone, calls, unpriced, g)
		}
		if *pr.Members[0].Price != (proofPrice{Input: 1, Output: 2, CacheRead: 0.1, CacheWrite: 1.25, CacheWrite1h: 1.25}) {
			t.Fatalf("%s: cheap's price %+v", c.period, *pr.Members[0].Price)
		}
		if len(pr.Recent) != c.recent {
			t.Fatalf("%s: recent %+v", c.period, pr.Recent)
		}
		for i := 1; i < len(pr.Recent); i++ {
			if pr.Recent[i].Time.After(pr.Recent[i-1].Time) {
				t.Fatalf("%s: recent out of order %+v", c.period, pr.Recent)
			}
		}
	}
	// a group with nothing to weigh, or none at all
	var none savedProof
	for _, q := range []string{"group=solo&period=7d", "group=nope&period=7d", "period=7d"} {
		if code := get("/api/groups/saved/proof?"+q, &none); code != 404 {
			t.Fatalf("%s: %d", q, code)
		}
	}
	// many calls: the latest proofRecent, the newest first
	now := time.Now()
	for i := range 3 * proofRecent {
		usage.Append(usage.Record{Requested: "group/mix", Provider: "cheap", Model: "m-cheap", Input: 1000 + i, Time: now.Add(-time.Duration(3*proofRecent-i) * time.Second), Status: 200})
	}
	routingSaved.Lock()
	routingSaved.out = nil
	routingSaved.Unlock()
	var pr savedProof
	if code := get("/api/groups/saved/proof?group=mix&period=7d", &pr); code != 200 || len(pr.Recent) != proofRecent {
		t.Fatalf("%d %d", code, len(pr.Recent))
	}
	if pr.Recent[0].Input != 1000+3*proofRecent-1 || pr.Recent[proofRecent-1].Input != 1000+2*proofRecent || pr.Calls != 2+3*proofRecent {
		t.Fatalf("recent: first %+v last %+v, %d calls", pr.Recent[0], pr.Recent[proofRecent-1], pr.Calls)
	}
}

// A call's 1-hour cache writes are in its evidence, with the rate they
// are billed at, so its cost is worked out again from what the evidence
// says alone (ManTouMT, #9328: 80K of 100K writes at the 1-hour rate,
// which the proof left out, so its figures didn't add up to its costs). A
// model with no 1-hour rate of its own bills them at the 5-minute one,
// and its evidence says so.
func TestSavedProofOneHourCacheWrites(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name        string
		cheap, dear catalog.Price
		w1h         float64 // dear's rate for a 1-hour write
	}{
		{"own rate", catalog.Price{Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25, CacheWrite1h: 2},
			catalog.Price{Input: 2, Output: 10, CacheRead: 0.2, CacheWrite: 2.5, CacheWrite1h: 4}, 4},
		{"5-minute rate", catalog.Price{Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25},
			catalog.Price{Input: 2, Output: 10, CacheRead: 0.2, CacheWrite: 2.5}, 2.5},
	} {
		// two calls, the second's 1-hour writes over its writes (as
		// CostSplit bills them, no more than the writes)
		calls := []usage.Record{
			{Time: now.Add(-time.Hour), Provider: "cheap", Model: "m", Input: 100_000, Output: 5_000, CacheRead: 30_000, CacheWrite: 100_000, CacheWrite1h: 80_000},
			{Time: now, Provider: "cheap", Model: "m", Input: 1_000, CacheWrite: 10_000, CacheWrite1h: 50_000},
		}
		var pr *savedProof
		var s groupSaving
		for _, r := range calls {
			cost, alone := r.CostAt(c.cheap), r.CostAt(c.dear)
			pr = pr.add(r, &c.cheap, cost, alone)
			s.Calls++
			s.Cost += cost
			s.Alone += alone
		}
		s.Member = "dear/m"
		pr.done("g", usage.Period("7d"), dear{name: "G", price: c.dear}, s)
		if pr.Price.CacheWrite1h != c.w1h {
			t.Fatalf("%s: the priciest's 1-hour rate %+v, want %v", c.name, pr.Price, c.w1h)
		}
		m := pr.Members[0]
		if len(pr.Members) != 1 || m.CacheWrite != 110_000 || m.CacheWrite1h != 90_000 || m.Price == nil || m.Price.CacheWrite1h != c.cheap.OneHour() {
			t.Fatalf("%s: member %+v", c.name, pr.Members)
		}
		// worked out from the evidence alone, it is the row's figure
		at := func(p proofPrice, in, out, cr, cw, cw1h int) float64 {
			return (float64(in)*p.Input + float64(out)*p.Output + float64(cr)*p.CacheRead +
				float64(cw-cw1h)*p.CacheWrite + float64(cw1h)*p.CacheWrite1h) / 1e6
		}
		if cost, alone := at(*m.Price, m.Input, m.Output, m.CacheRead, m.CacheWrite, m.CacheWrite1h), at(pr.Price, m.Input, m.Output, m.CacheRead, m.CacheWrite, m.CacheWrite1h); !near(cost, s.Cost) || !near(alone, s.Alone) {
			t.Fatalf("%s: the evidence says %v / %v, the row %v / %v", c.name, cost, alone, s.Cost, s.Alone)
		}
		for _, call := range pr.Recent {
			if cost, alone := at(*m.Price, call.Input, call.Output, call.CacheRead, call.CacheWrite, call.CacheWrite1h), at(pr.Price, call.Input, call.Output, call.CacheRead, call.CacheWrite, call.CacheWrite1h); !near(cost, call.Cost) || !near(alone, call.Alone) {
				t.Fatalf("%s: call %+v says %v / %v", c.name, call, cost, alone)
			}
		}
	}
}
