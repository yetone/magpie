package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
