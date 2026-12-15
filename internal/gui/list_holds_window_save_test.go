package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// qzcn2 on X: a relay's list, fetched while its server said 262144, held
// the 393216 its user then set in the editor for all its models down to
// 262144, on the page and in every agent's window. The editor's save of
// such a window fetches the list again on that save, so the window the
// server takes now is had at once; a save that changes something else
// asks nothing.
func TestEditorWindowSetOverAHeldListFetchesIt(t *testing.T) {
	sandboxHome(t)
	var window atomic.Int64
	var asked atomic.Int32
	window.Store(262144)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{
			{"id": "strata-pro", "object": "model", "context_length": window.Load()},
			{"id": "strata-air", "object": "model", "context_length": window.Load()},
		}})
	}))
	defer srv.Close()
	if err := provider.Save(provider.Provider{ID: "strata", Name: "Strata", Chat: srv.URL + "/v1", Key: "sk-strata"}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("strata")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	window.Store(393216)
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	save := func(more string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(`{"id":"strata","name":"Strata","chat":"`+srv.URL+`/v1"`+more+`}`)))
		if w.Code != 200 {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
	}
	windows := func() map[string]int {
		out := map[string]int{}
		for _, e := range provider.Served() {
			if strings.HasPrefix(e.ID, "strata/") {
				out[e.ID] = e.Context
			}
		}
		p, err := provider.Find("strata")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range providerInfo(*p, nil).Models {
			out["page:"+m.ID] = m.Context
		}
		return out
	}
	before := asked.Load()
	save(`,"contexts":{"*":393216}`)
	got := windows()
	if len(got) != 4 {
		t.Fatalf("windows: %v", got)
	}
	for k, n := range got {
		if n != 393216 {
			t.Errorf("%s: %d after the save, want 393216 (%v)", k, n, got)
		}
	}
	if asked.Load() != before+1 {
		t.Fatalf("list asked %d times on the save", asked.Load()-before)
	}
	// saved again, the window as it was: not asked
	save(`,"contexts":{"*":393216}`)
	if asked.Load() != before+1 {
		t.Fatalf("a save that holds nothing asked the list (%d times)", asked.Load()-before)
	}
}
