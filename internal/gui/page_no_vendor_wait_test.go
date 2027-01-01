package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// The window's pages are drawn from what is known: with a subscription's
// first usage reading still out, none of their reads waits for it.
// Settings did, for its searcher and its image model, and again for each
// model it ranked: 3 to 19s an open while the vendor was slow (#12168).
func TestPagesWaitForNoUsageReading(t *testing.T) {
	// an account of this run's own: the last run's reading is still kept
	codexSignedInAs(t, fmt.Sprintf("a%d@x.y", time.Now().UnixNano()))
	yes := true
	hold := make(chan struct{})
	asked := make(chan struct{})
	say := sync.OnceFunc(func() { close(asked) })
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/usage") {
			say()
			select {
			case <-hold:
			case <-r.Context().Done():
			}
		}
		w.WriteHeader(503)
	}))
	t.Cleanup(fake.Close)
	old := provider.CodexBase
	provider.CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })
	// models that see, for the image model left to magpie to be picked from
	if err := catalog.SaveLive("codex", provider.CodexBase, []catalog.Model{
		{ID: "gpt-5.5", Context: 400000, Images: true, ImageInput: &yes},
		{ID: "gpt-5.4-mini", Context: 400000, Images: true, ImageInput: &yes},
	}); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAllowances()
	t.Cleanup(func() {
		close(hold)
		if n := provider.ReadsOutEnded(time.Minute); n > 0 {
			t.Errorf("%d usage readings still out", n)
		}
		provider.ForgetAllowances()
	})
	if !provider.FirstAskWaits("codex") {
		t.Fatal("a reading known before the pages were read: nothing to wait for")
	}

	h := Handler(nil, nil)
	pages := []string{"settings", "memory/distill"}
	for page := range slowPages {
		if page != "settings" {
			pages = append(pages, page)
		}
	}
	for _, page := range pages {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/"+page, nil))
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", page, rec.Code, rec.Body)
		}
		// waited for once, it isn't waited for again
		if !provider.FirstAskWaits("codex") {
			t.Fatalf("/api/%s waited for the vendor's usage reading", page)
		}
		if page == "settings" {
			select {
			case <-asked:
			case <-time.After(30 * time.Second):
				t.Fatal("Settings asked for no allowance: this test holds nothing")
			}
		}
	}
}
