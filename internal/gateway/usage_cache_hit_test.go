package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The usage reads say the share of the prompt read from the cache (#10921,
// jinpwng on X), as the Usage page works it out: cache_read over input,
// cache_read and cache_write, less the prompt of calls whose vendor
// counted no cache, which says nothing either way. None when no call's
// vendor counted its prompt.
func TestUsageCacheHitRate(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	now := time.Now()
	for i, r := range []usage.Record{
		{Agent: "codex", Provider: "relay", Model: "m1", Input: 100, CacheRead: 600, CacheWrite: 100},
		{Agent: "codex", Provider: "relay", Model: "m1", Input: 200},
		// counted no cache: out of both sides
		{Agent: "codex", Provider: "relay", Model: "m1", Input: 5000, CacheUnknown: true},
		{Agent: "pi", Provider: "relay", Model: "m2", Input: 900, CacheUnknown: true},
	} {
		r.Time, r.Status = now.Add(-time.Duration(10-i)*time.Minute), 200
		usage.Append(r)
	}
	h := lanGuard(New().Handler())
	get := func(path string, into any) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), into) != nil {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	is := func(what string, got *float64, want float64) {
		t.Helper()
		if want < 0 {
			if got != nil {
				t.Errorf("%s: cache_hit_rate %v, want none", what, *got)
			}
			return
		}
		if got == nil || *got < want-1e-9 || *got > want+1e-9 {
			t.Errorf("%s: cache_hit_rate %v, want %v", what, got, want)
		}
	}
	var sum usageapi.Usage
	get("/v1/magpie/usage?period=all", &sum)
	is("summary", sum.CacheHitRate, 0.6) // 600 / (100+600+100+200)
	for _, g := range sum.Agents {
		is("agent "+g.ID, g.CacheHitRate, map[string]float64{"codex": 0.6, "pi": -1}[g.ID])
	}
	for _, g := range sum.Models {
		is("model "+g.ID, g.CacheHitRate, map[string]float64{"relay/m1": 0.6, "relay/m2": -1}[g.ID])
	}
	var page usageapi.Ledger
	get("/v1/magpie/usage/requests?period=all&limit=1", &page)
	is("requests", page.CacheHitRate, 0.6)
	page = usageapi.Ledger{}
	get("/v1/magpie/usage/requests?period=all&agent=pi", &page)
	is("pi's requests", page.CacheHitRate, -1)
	sum = usageapi.Usage{}
	get("/v1/magpie/usage?period=all&agent=pi", &sum)
	is("pi's summary", sum.CacheHitRate, -1)
}
