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
	"github.com/yetone/magpie/internal/usage"
)

func TestRoutingEffectiveCosts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	save := func(input float64) {
		t.Helper()
		if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
			"relay/m": {Input: &input, Output: new(float64(8)), CacheRead: new(float64(0.5)), CacheWrite: new(float64(2.5))},
			"free/m":  {Input: new(float64(0)), Output: new(float64(0)), CacheRead: new(float64(0)), CacheWrite: new(float64(0))},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	save(2)
	routes := []gateway.Route{
		{ID: 1, Session: "conversation", ParentSession: "parent-conversation", Usage: []gateway.RouteUsage{
			{Provider: "relay", Model: "m", Input: 2000, Output: 500, CacheRead: 4000, CacheWrite: 1000},
			{Provider: "relay", Model: "m", Input: 1000, Output: 100},
		}},
		{ID: 2, Usage: []gateway.RouteUsage{{Provider: "free", Model: "m", Input: 1000}}},
		{ID: 3, Tokens: 1000}, // old history: no token tiers, price unknown
	}
	got := pricedRoutes(routes)
	if !got[0].Priced || math.Abs(got[0].Cost-0.0153) > 1e-12 {
		t.Fatalf("all tiers and attempts: %+v", got[0])
	}
	if !got[1].Priced || got[1].Cost != 0 {
		t.Fatalf("explicit zero price: %+v", got[1])
	}
	if got[2].Priced {
		t.Fatalf("old history treated as free: %+v", got[2])
	}
	save(4)
	if updated := pricedRoutes(routes)[0]; math.Abs(updated.Cost-0.0213) > 1e-12 {
		t.Fatalf("price change ignored: %+v", updated)
	}
	// The enriched route list must override the embedded trace list in JSON.
	b, err := json.Marshal(traceJSON{TraceState: gateway.TraceState{Seq: 1, Routes: routes}, Routes: got})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Routes []routeJSON `json:"routes"`
		Seq    int64       `json:"seq"`
	}
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Seq != 1 || len(decoded.Routes) != 3 || !decoded.Routes[0].Priced || decoded.Routes[0].Session != "conversation" || decoded.Routes[0].ParentSession != "parent-conversation" {
		t.Fatalf("API response %s", b)
	}
}

// A route opened from the ledger gets the same pricing as the request list.
func TestRouteLookupPricing(t *testing.T) {
	sandboxHome(t)
	old := served.Swap(nil)
	t.Cleanup(func() { served.Store(old) })
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"free/m": {Input: new(float64(0)), Output: new(float64(0)), CacheRead: new(float64(0)), CacheWrite: new(float64(0))},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), "2026-10-01.jsonl"), []byte(`{"id":123,"model":"m","done":true,"usage":[{"provider":"free","model":"m","in":100,"out":10},{"provider":"unknown","model":"m","in":100,"out":10}]}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	traceRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/route?id=123&day=2026-10-01", nil))
	var row routeJSON
	if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || row.ID != 123 || !row.Priced || row.Cost != 0 || row.Unpriced != 1 {
		t.Fatalf("lookup price: %+v; status %d", row, w.Code)
	}
}

// FunnyPartMent on X: the ChatGPT subscription's cost carries Fast's and
// Ultrafast's multiples and the long-context rate. The Routing page priced
// a route's usage with no tier, so a Fast call there cost what a standard
// one did. Each route is priced at its tier, an Ultrafast one at its
// day's rate, as the ledger prices it; Claude's fast mode keeps its own.
// The catalog is models.dev's bytes for gpt-6.1-sol, gpt-6.2-sol and
// claude-opus-5-5.
func TestRoutingPricesTheTier(t *testing.T) {
	sandboxHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","models":{`+
		`"gpt-6.1-sol":{"id":"gpt-6.1-sol","cost":{"input":2,"output":10,"cache_read":0.1,"cache_write":2.5,"tiers":[{"input":4,"output":15,"cache_read":0.2,"cache_write":5,"tier":{"type":"context","size":272000}}]},"experimental":{"modes":{"fast":{"cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":5},"provider":{"body":{"service_tier":"priority"}}},"ultrafast":{"cost":{"input":12,"output":60,"cache_read":0.6,"cache_write":15},"provider":{"body":{"service_tier":"ultrafast"}}}}}},`+
		`"gpt-6.2-sol":{"id":"gpt-6.2-sol","cost":{"input":2,"output":10,"cache_read":0.1,"cache_write":2.5,"tiers":[{"input":4,"output":15,"cache_read":0.2,"cache_write":5,"tier":{"type":"context","size":272000}}]},"experimental":{"modes":{"fast":{"cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":5},"provider":{"body":{"service_tier":"priority"}}},"ultrafast":{"provider":{"body":{"service_tier":"ultrafast"}}}}}}}},`+
		`"anthropic":{"id":"anthropic","models":{`+
		`"claude-opus-5-5":{"id":"claude-opus-5-5","cost":{"input":4,"output":20,"cache_read":0.2,"cache_write":5},"experimental":{"modes":{"fast":{"cost":{"input":8,"output":40,"cache_read":0.4,"cache_write":10},"provider":{"body":{"speed":"fast"},"headers":{"anthropic-beta":"fast-mode-2026-02-01"}}}}}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	pt, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	change := time.Date(2027, 3, 1, 0, 0, 0, 0, pt)
	before, after := change.Add(-time.Hour), change.Add(time.Hour)
	std := func(in, out int) float64 { return (float64(in)*2 + float64(out)*10) / 1e6 }
	long := func(in, out int) float64 { return (float64(in)*4 + float64(out)*15) / 1e6 }
	opus := func(in, out int) float64 { return (float64(in)*4 + float64(out)*20) / 1e6 }
	cases := []struct {
		name                   string
		prov, model, sent, srv string
		at                     time.Time
		in, out                int
		want                   float64
	}{
		{"Codex Fast", "codex", "gpt-6.1-sol", "priority", "", after, 1000, 100, 2 * std(1000, 100)},
		{"Codex standard", "codex", "gpt-6.1-sol", "", "", after, 1000, 100, std(1000, 100)},
		{"Codex Ultrafast", "codex", "gpt-6.1-sol", "ultrafast", "", after, 1000, 100, 6 * std(1000, 100)},
		{"Codex long context, Fast", "codex", "gpt-6.1-sol", "priority", "", after, 300_000, 100, 2 * long(300_000, 100)},
		{"API Fast run at the default tier", "openai", "gpt-6.1-sol", "priority", "default", after, 1000, 100, std(1000, 100)},
		{"Codex Ultrafast in the promotion", "codex", "gpt-6.2-sol", "ultrafast", "", before, 1000, 100, 3 * std(1000, 100)},
		{"Codex Ultrafast from March 1st", "codex", "gpt-6.2-sol", "ultrafast", "", after, 1000, 100, 6 * std(1000, 100)},
		{"Claude fast", "anthropic", "claude-opus-5-5", "fast", "", after, 1000, 100, 2 * opus(1000, 100)},
		{"Claude standard", "anthropic", "claude-opus-5-5", "", "", after, 1000, 100, opus(1000, 100)},
	}
	routes := make([]gateway.Route, len(cases))
	for i, c := range cases {
		routes[i] = gateway.Route{ID: int64(i + 1), Time: c.at, Done: true, Status: 200, Usage: []gateway.RouteUsage{
			{Provider: c.prov, Model: c.model, Input: c.in, Output: c.out, Tier: c.sent, TierServed: c.srv}}}
	}
	for i, got := range pricedRoutes(routes) {
		c := cases[i]
		if !got.Priced || math.Abs(got.Cost-c.want) > 1e-9 {
			t.Errorf("%s: the Routing page prices it %v (priced %v), want %v", c.name, got.Cost, got.Priced, c.want)
		}
		rec := usage.Record{Time: c.at, Provider: c.prov, Model: c.model, TierSent: c.sent, TierServed: c.srv, Input: c.in, Output: c.out}
		if pr := usage.Pricer()(rec); pr == nil || math.Abs(rec.CostAt(*pr)-got.Cost) > 1e-9 {
			t.Errorf("%s: the Routing page's %v is not the ledger's (%+v)", c.name, got.Cost, pr)
		}
	}
}
