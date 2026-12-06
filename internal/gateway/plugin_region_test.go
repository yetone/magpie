package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Kiro lists by where it is asked from: from China, no Claude model. A
// relist made while ajyxqo8's VPN was off set the Claude pick aside, and
// with the VPN on again Claude Code was refused "unknown model" until the
// models were fetched by hand (Discord). A request for a model the
// plugin's list left out now has the list read again, through the
// plugin's models hook, and is served once the vendor lists it; while it
// still doesn't, the list isn't read again for every request.
func TestPluginListReadAgainForALeftModel(t *testing.T) {
	dir := t.TempDir()
	region := filepath.Join(dir, "region")
	asks := filepath.Join(dir, "asks")
	at := func(r string) {
		t.Helper()
		if err := os.WriteFile(region, []byte(r), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at("us")
	t.Setenv("FAKE_REGION", region)
	t.Setenv("FAKE_MODELS_LOG", asks)
	var served atomic.Int64
	pid := besideFake(t, "regionco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		served.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, anthropicSSE("hi"))
	}))
	if err := provider.Save(provider.Provider{ID: pid, Models: []string{"fake-claude", "fake-1"}}); err != nil {
		t.Fatal(err)
	}
	ask := func() *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"fake-claude","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("anthropic-version", "2023-06-01")
		New().Handler().ServeHTTP(rec, req)
		return rec
	}
	hooked := func() int {
		b, _ := os.ReadFile(asks)
		return strings.Count(string(b), "asked ")
	}
	refetch := func() {
		t.Helper()
		p, err := provider.Find(pid)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, _, err := p.Refetch(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if rec := ask(); rec.Code != 200 {
		t.Fatalf("before the list shrank: %d %s", rec.Code, rec.Body)
	}

	// the VPN off: the list read from China leaves Claude out
	at("cn")
	refetch()
	if p, _ := provider.Find(pid); !slices.Equal(p.Delisted, []string{"fake-claude"}) {
		t.Fatalf("picks %v, set aside %v", p.Models, p.Delisted)
	}
	n := served.Load()
	before := hooked()
	if rec := ask(); rec.Code != 404 {
		t.Fatalf("served while the list leaves it out: %d %s", rec.Code, rec.Body)
	}
	if hooked() != before+1 {
		t.Fatalf("the models hook was asked %d times for a left model, want 1", hooked()-before)
	}
	// still out: not read again within its gap
	if rec := ask(); rec.Code != 404 || hooked() != before+1 {
		t.Fatalf("%d, the hook asked %d times", rec.Code, hooked()-before)
	}

	// the VPN on again: the list read for the request has it, and it is
	// served
	at("us")
	provider.MissingReadSoonForTest(pid)
	if rec := ask(); rec.Code != 200 {
		t.Fatalf("after the VPN came back: %d %s", rec.Code, rec.Body)
	}
	if served.Load() != n+1 || hooked() != before+2 {
		t.Fatalf("the vendor served %d, the hook asked %d times", served.Load()-n, hooked()-before)
	}
	if p, _ := provider.Find(pid); !slices.Contains(p.Models, "fake-claude") || len(p.Delisted) != 0 {
		t.Fatalf("the pick didn't come back: picks %v, set aside %v", p.Models, p.Delisted)
	}

	// Claude Code counts tokens before it asks: the count reads the list
	// again too
	at("cn")
	refetch()
	at("us")
	provider.MissingReadSoonForTest(pid)
	before = hooked()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(`{"model":"fake-claude","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("anthropic-version", "2023-06-01")
	New().Handler().ServeHTTP(rec, req)
	if hooked() != before+1 {
		t.Fatalf("count_tokens: the models hook was asked %d times, want 1 (%d %s)", hooked()-before, rec.Code, rec.Body)
	}
	if p, _ := provider.Find(pid); !slices.Contains(p.Models, "fake-claude") {
		t.Fatalf("count_tokens: the pick didn't come back: picks %v, set aside %v", p.Models, p.Delisted)
	}
}
