package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #10225: non-key-refusal search HTTP failures keep their status in usage logs,
// and transient upstream errors (5xx, "temporarily unavailable") retry briefly
// before failing without resting the key/account.
func TestSearchAPIKeysRetriesTransientAndLogsStatus(t *testing.T) {
	fresh(t)
	oldWait := searchRetryWait
	searchRetryWait = 0
	t.Cleanup(func() { searchRetryWait = oldWait })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n <= 2 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"Web search is temporarily unavailable. Please try again in a few moments."}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"Go","url":"https://go.dev","content":"go lang"}]}`))
	}))
	t.Cleanup(srv.Close)

	s := New()
	a := provider.SearchAPI{Vendor: "tavily", Key: "tvly-key", URL: srv.URL}
	pages, err := s.askSearchAPIKeys(context.Background(), a, "golang")
	if err != nil {
		t.Fatalf("transient 503 failed instead of recovering on retry: %v", err)
	}
	if len(pages) != 1 || pages[0].URL != "https://go.dev" {
		t.Fatalf("unexpected pages: %+v", pages)
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("hits=%d, want 3 (2 transient 503 + 1 success)", got)
	}
	// Key must not be rested after transient 503.
	if r, ok := searchKeyRest("tavily", "tvly-key", time.Now()); ok {
		t.Fatalf("transient 503 rested key: %+v", r)
	}
	rows, _ := searchRows(t)
	var n503, n200 int
	for _, row := range rows {
		if row.Status == http.StatusServiceUnavailable {
			n503++
		}
		if row.Status == http.StatusOK {
			n200++
		}
	}
	if n503 != 2 || n200 != 1 {
		t.Fatalf("logged statuses: 503=%d 200=%d (rows=%+v), want 503=2 200=1", n503, n200, rows)
	}
}

func TestSearchAPIKeysDoesNotRetryPermanent400AndLogsStatus(t *testing.T) {
	fresh(t)
	oldWait := searchRetryWait
	searchRetryWait = 0
	t.Cleanup(func() { searchRetryWait = oldWait })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid query parameter"}`))
	}))
	t.Cleanup(srv.Close)

	s := New()
	a := provider.SearchAPI{Vendor: "tavily", Key: "tvly-key", URL: srv.URL}
	if _, err := s.askSearchAPIKeys(context.Background(), a, "bad"); err == nil {
		t.Fatal("expected 400 error")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("permanent 400 tried %d times, want 1", got)
	}
	rows, _ := searchRows(t)
	if len(rows) != 1 || rows[0].Status != http.StatusBadRequest {
		t.Fatalf("logged rows=%+v, want 1 row with status 400", rows)
	}
}

func TestSearchSignedInRetriesTransientAndLogsStatus(t *testing.T) {
	fresh(t)
	oldWait := searchRetryWait
	oldRun := runPluginSearchAs
	searchRetryWait = 0
	t.Cleanup(func() {
		searchRetryWait = oldWait
		runPluginSearchAs = oldRun
	})

	const spec = "@acme/opencode-cursor-search@1.0.0"
	const vendorID = "cursor-search:search"
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(settings.Dir(), "plugins.json"), `{"plugins":[{"spec":"`+spec+`"}]}`)
	write(filepath.Join(settings.Dir(), "plugin-searches.json"), `{"`+spec+`":[{"id":"search","name":"Cursor","auth":"cursor"}]}`)
	write(filepath.Join(settings.Dir(), "plugin-providers.json"), `[{"id":"cursor","spec":"`+spec+`","name":"Cursor","methods":[{"type":"oauth","label":"Sign in"}],"models":[{"id":"m1","name":"M1"}]}]`)
	write(plugin.AuthPath(), `{"cursor":{"type":"oauth","access":"tok","refresh":"ref","expires":4102444800000,"accountId":"u@example.com"}}`)

	var calls atomic.Int32
	runPluginSearchAs = func(ctx context.Context, pluginSpec, vid, query string, count int, account string) ([]plugin.SearchPage, error) {
		switch calls.Add(1) {
		case 1:
			// HTTP 503 surfaced through plugin.SearchRefused (non-key refusal)
			return nil, plugin.SearchRefused{Status: http.StatusServiceUnavailable, Msg: "upstream overloaded"}
		case 2:
			// Statusless transient message like Cursor's "Web search is temporarily unavailable..."
			return nil, errors.New("Web search is temporarily unavailable. Please try again in a few moments.")
		default:
			return []plugin.SearchPage{{Title: "Recovered", URL: "https://example.com/ok", Text: "ok"}}, nil
		}
	}

	s := New()
	pages, err := s.askSearchAPIKeys(context.Background(), provider.SearchAPI{Vendor: vendorID}, "test")
	if err != nil {
		t.Fatalf("signed-in transient failure did not recover: %v", err)
	}
	if len(pages) != 1 || pages[0].Title != "Recovered" {
		t.Fatalf("unexpected pages: %+v", pages)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("calls=%d, want 3", got)
	}
	rows, _ := searchRows(t)
	var n503, n0, n200 int
	for _, row := range rows {
		switch row.Status {
		case http.StatusServiceUnavailable:
			n503++
		case 0:
			n0++
		case http.StatusOK:
			n200++
		}
	}
	if n503 != 1 || n0 != 1 || n200 != 1 {
		t.Fatalf("logged statuses: 503=%d 0=%d 200=%d (rows=%+v), want 1/1/1", n503, n0, n200, rows)
	}
}
