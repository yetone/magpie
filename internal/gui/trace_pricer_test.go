package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// The Routing page asks for the trace up to four times a second while
// replies stream, and each answer priced its routes at a copy of the
// settings of their own (settings.Load, a deep copy of every map in a
// long-used magpie's settings.json): most of what pricing them cost. They
// are priced at the settings every reader shares, read again once the
// file changes, and when it can't be read at all the routes are not
// priced, rather than at the defaults' prices, which leave out a price
// the user set.
func TestRoutingTracePricesAtSharedSettings(t *testing.T) {
	sandboxHome(t)
	// a catalog that lists a model, priced with no price of the user's
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	os.WriteFile(catalog.CachePath(), []byte(`{"anthropic":{"id":"anthropic","models":{
	  "claude-fable-5":{"id":"claude-fable-5","cost":{"input":10,"output":50,"cache_read":1,"cache_write":12.5}}}}}`), 0o644)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	price := func(in, out float64) {
		t.Helper()
		if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
			"routed/m": {Input: new(in), Output: new(out), CacheRead: new(0.0), CacheWrite: new(0.0)},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	price(1, 2)
	now := time.Now()
	own := gateway.Route{ID: 1, Time: now, Agent: "codex", Provider: "routed", Model: "m", Done: true, Status: 200,
		Usage: []gateway.RouteUsage{{Provider: "routed", Model: "m", Input: 1_000_000, Output: 1_000_000}}}
	listed := gateway.Route{ID: 2, Time: now, Agent: "claude", Provider: "anthropic", Model: "claude-fable-5", Done: true, Status: 200,
		Usage: []gateway.RouteUsage{{Provider: "anthropic", Model: "claude-fable-5", Input: 1_000_000, Output: 1_000_000}}}
	costs := func() (float64, bool, bool) {
		t.Helper()
		out := pricedRoutes([]gateway.Route{own, listed})
		if len(out) != 2 {
			t.Fatalf("%d routes", len(out))
		}
		if out[0].Priced && out[1].Priced && out[1].Cost <= 0 {
			t.Fatalf("the listed model's route priced at %v", out[1].Cost)
		}
		return out[0].Cost, out[0].Priced, out[1].Priced
	}
	if cost, ok, listedOK := costs(); !ok || math.Abs(cost-3) > 1e-9 || !listedOK {
		t.Fatalf("priced %v at %v (listed model priced %v), want 3 at the user's price", ok, cost, listedOK)
	}

	// the page's answers, the whole handler, while replies stream
	s := gateway.New()
	was := served.Load()
	served.Store(s)
	t.Cleanup(func() { served.Store(was) })
	mux := http.NewServeMux()
	traceRoutes(mux)
	n := settings.Copies()
	for range 20 {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/trace?after=0", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("trace: %d %.200s", w.Code, w.Body)
		}
		costs()
	}
	if got := settings.Copies() - n; got != 0 {
		t.Fatalf("20 answers and 20 pricings copied the unchanged settings %d times, want none", got)
	}

	// a change of the price is read at once
	price(2, 4)
	if cost, ok, _ := costs(); !ok || math.Abs(cost-6) > 1e-9 {
		t.Fatalf("after the price changed: priced %v at %v, want 6", ok, cost)
	}

	// settings.json there but unreadable: what the user set is unknown,
	// so nothing is priced, the catalog's model neither
	path := settings.Path()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.LoadChecked(); err == nil {
		t.Fatal("a folder in settings.json's place read as settings")
	}
	if _, ok, listedOK := costs(); ok || listedOK {
		t.Fatalf("with settings.json unreadable: priced %v, listed model priced %v; want both unknown", ok, listedOK)
	}
	out := pricedRoutes([]gateway.Route{own})
	if b, _ := json.Marshal(out[0]); out[0].Unpriced != 1 || out[0].Cost != 0 {
		t.Fatalf("an unknown price reads %s", b)
	}
}
