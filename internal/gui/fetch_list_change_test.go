package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// chen on Discord (v0.1.5636): Fetch models said only "{p}: {n} models",
// and the user had to remember the last count to see whether the vendor's
// list changed. The answer now says which models the list gained and
// lost since the one before, and nothing on a first fetch, which has no
// list before it. Through the GUI's own routes, with a vendor whose list
// changes between fetches.
func TestFetchModelsSaysHowTheListChanged(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("APPDATA", filepath.Join(h, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".data"))
	var mu sync.Mutex
	// down while the provider is saved, whose own fetch then fails: the
	// editor's Fetch models after it is the first list there is
	ids, down := []string{"m1", "m2", "m3"}, true
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if down {
			mu.Unlock()
			http.Error(rw, `{"error":{"message":"down"}}`, http.StatusServiceUnavailable)
			return
		}
		var b []string
		for _, id := range ids {
			b = append(b, `{"id":"`+id+`","object":"model","owned_by":"relay"}`)
		}
		mu.Unlock()
		_, _ = rw.Write([]byte(`{"object":"list","data":[` + strings.Join(b, ",") + `]}`))
	}))
	t.Cleanup(srv.Close)
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	type answer struct {
		Count  int                  `json:"count"`
		Change *provider.ListChange `json:"change"`
	}
	fetch := func(list ...string) answer {
		t.Helper()
		mu.Lock()
		ids, down = list, false
		mu.Unlock()
		var a answer
		if err := json.Unmarshal(post("/api/provider/models", `{"id":"relay"}`), &a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	post("/api/provider/save", `{"id":"relay","name":"Relay","chat":"`+srv.URL+`/v1","key":"sk-a","new":true}`)
	if p, err := provider.Find("relay"); err != nil {
		t.Fatal(err)
	} else if _, had := p.ListedIDs(); had {
		t.Fatal("a provider whose list was never had has a vendor list before its first fetch")
	}

	// the first fetch: no list before it to differ from
	if a := fetch("m1", "m2", "m3"); a.Count != 3 || a.Change != nil {
		t.Fatalf("first fetch: count %d, change %+v; want 3 and none", a.Count, a.Change)
	}
	same := func(what string, a answer, count int, added, removed []string) {
		t.Helper()
		if a.Count != count || a.Change == nil || !slices.Equal(a.Change.Added, added) || !slices.Equal(a.Change.Removed, removed) {
			t.Fatalf("%s: count %d, change %+v; want %d, added %v, removed %v", what, a.Count, a.Change, count, added, removed)
		}
	}
	// the same list again: a change with nothing in it, "same as last time"
	same("unchanged", fetch("m1", "m2", "m3"), 3, []string{}, []string{})
	// two added
	same("added", fetch("m1", "m2", "m3", "m4", "m5"), 5, []string{"m4", "m5"}, []string{})
	// one gone
	same("removed", fetch("m1", "m2", "m4", "m5"), 4, []string{}, []string{"m3"})
	// both at once, against the list fetched just before, not the first
	same("both", fetch("m1", "m4", "m6"), 3, []string{"m6"}, []string{"m2", "m5"})
}
