package gui

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Request details price a call at the key it went out on, as the CSV does
// (#8112). Both calls have the reporter's token counts, on two keys of one
// provider.
func TestRouteKeyCostsMatchRequestCSV(t *testing.T) {
	sandboxHome(t)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","models":{"gpt-6.2-sol":{"id":"gpt-6.2-sol","cost":{"input":2,"output":10,"cache_read":0.1}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"fixture-reply","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":54342,"completion_tokens":2542,"prompt_tokens_details":{"cached_tokens":53760}}}`)
	}))
	defer up.Close()
	discount, premium := provider.KeyID("fixture-discount"), provider.KeyID("fixture-premium")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL, Models: []string{"gpt-6.2-sol"},
		Key: "fixture-discount", KeyName: "Discount", Keys: []provider.KeyAccount{{Key: "fixture-premium", Name: "Premium"}},
		KeyPriceRates: map[string]float64{discount: 0.22, premium: 1.5}}); err != nil {
		t.Fatal(err)
	}
	s := gateway.New()
	was := served.Swap(s)
	t.Cleanup(func() { served.Store(was) })
	for i, key := range []string{discount, premium} {
		if err := provider.UseKey("relay", key); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"relay/gpt-6.2-sol","messages":[{"role":"user","content":"fixture `+strconv.Itoa(i)+`"}]}`))
		r.Header.Set("User-Agent", "pi/1.7.0")
		s.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("gateway call %d: %d %.200s", i, w.Code, w.Body)
		}
	}
	rows, _, _ := usage.Ledger(usage.All, usage.Filter{Provider: "relay"})
	if len(rows) != 2 {
		t.Fatalf("ledger calls: %+v", rows)
	}
	wants := map[string]float64{discount: 0.0070312, premium: 0.04794}
	byRoute := make(map[int64]usage.Row)
	for _, row := range rows {
		if !row.Priced || math.Abs(row.Cost-wants[row.ProviderKeyID]) > 1e-12 || row.Input != 582 || row.Output != 2542 || row.CacheRead != 53760 {
			t.Fatalf("ledger did not preserve the sample or the actual key's rate: %+v", row)
		}
		byRoute[row.RouteID] = row
	}
	var out strings.Builder
	if err := usage.WriteCSV(&out, rows); err != nil {
		t.Fatal(err)
	}
	cells, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil || len(cells) != 3 {
		t.Fatalf("CSV: %v %s", err, out.String())
	}
	keyCol, costCol := slices.Index(cells[0], "provider_key_id"), slices.Index(cells[0], "cost_usd")
	if keyCol < 0 || costCol < 0 {
		t.Fatal("CSV lost its key or cost columns", cells[0])
	}
	for _, row := range cells[1:] {
		want := map[string]string{discount: "0.007031", premium: "0.047940"}[row[keyCol]]
		if row[costCol] != want {
			t.Errorf("CSV key %s cost %s, want %s", row[keyCol], row[costCol], want)
		}
	}
	mux := http.NewServeMux()
	traceRoutes(mux)
	routes := s.Trace(context.Background(), 0, 0).Routes
	if len(routes) != 2 {
		t.Fatalf("routing calls: %+v", routes)
	}
	for _, route := range routes {
		row, ok := byRoute[route.ID]
		if !ok {
			t.Fatalf("route %d has no ledger request", route.ID)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/route?id="+strconv.FormatInt(route.ID, 10), nil))
		var got routeJSON
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("request details: %d %s", w.Code, w.Body)
		}
		if !got.Priced || math.Abs(got.Cost-row.Cost) > 1e-12 {
			t.Errorf("request details cost %.9f disagrees with CSV key %s cost %.9f", got.Cost, row.ProviderKeyID, row.Cost)
		}
		if len(route.Usage) != 1 || route.Usage[0].PricingRecord(time.Time{}).ProviderKeyID != row.ProviderKeyID {
			t.Errorf("request history lost the billed key: %+v, ledger key %s", route.Usage, row.ProviderKeyID)
		}
	}

	// History written before names no key, and none is guessed from the key
	// selected now or the token counts.
	served.Store(nil)
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), "2000-01-01.jsonl"), []byte(`{"id":123,"model":"gpt-6.2-sol","done":true,"usage":[{"provider":"relay","model":"gpt-6.2-sol","in":582,"out":2542,"cache_read":53760}]}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/route?id=123&day=2000-01-01", nil))
	var old routeJSON
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &old) != nil || !old.Priced || math.Abs(old.Cost-0.03196) > 1e-12 {
		t.Fatalf("old history guessed a key: %d %s", w.Code, w.Body)
	}
}
