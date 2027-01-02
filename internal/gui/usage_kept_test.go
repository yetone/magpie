package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

// The Usage page with its Refresh every at Off asks for ?kept=1
// (VIDDsys39 on X): the cards as they were read last, and no vendor asked
// for them, at the first opening or a later one. The page's refresh button
// (?asked=1&all=1) reads, and a page with a period set reads as it did.
func TestUsageKeptAsksNoVendor(t *testing.T) {
	sandboxHome(t)
	provider.PlanQuotas(t.Context()) // as a test before this one: no plan, kept for a minute
	sandboxHome(t)                   // a home of its own, asked about anew
	var asked atomic.Int32
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = upstreamFake(func(r *http.Request) (*http.Response, error) {
		if err := netproxy.Held(r.Context()); err != nil { // as magpie's own transport does
			return nil, err
		}
		body, code := "{}", http.StatusNotFound
		if r.URL.Host+r.URL.Path == "opencode.ai/zen/go/v1/usage" {
			asked.Add(1)
			body, code = `{"usage":{"rolling":{"percent":5,"resetsAt":"2099-09-25T20:00:00Z"}}}`, http.StatusOK
		}
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Key: "go-k"}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	get := func(query string) (used float64, read bool) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/quotas"+query, nil))
		var cards []provider.SubscriptionQuota
		if err := json.Unmarshal(w.Body.Bytes(), &cards); w.Code != 200 || err != nil {
			t.Fatalf("%q: %d %s (%v)", query, w.Code, w.Body, err)
		}
		for _, c := range cards {
			if c.Name == "OpenCode Go" && len(c.Windows) > 0 {
				return c.Windows[0].Used, true
			}
		}
		return 0, false
	}

	if _, read := get("?kept=1"); read || asked.Load() != 0 {
		t.Fatalf("opened before anything was read: a reading %v, OpenCode asked %d times", read, asked.Load())
	}
	if used, read := get("?asked=1&all=1"); !read || used != 5 || asked.Load() != 1 {
		t.Fatalf("refreshed: %v%% (%v), OpenCode asked %d times, want 5%% and once", used, read, asked.Load())
	}
	if used, read := get("?kept=1"); !read || used != 5 || asked.Load() != 1 {
		t.Fatalf("opened again: %v%% (%v), OpenCode asked %d times, want 5%% and once", used, read, asked.Load())
	}
}
