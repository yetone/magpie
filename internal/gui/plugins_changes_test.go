package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// /api/plugins/changes says what each named package's versions changed
// (plugins#1736), and a changes.json that can't be read, or isn't one, is
// no notes: 200 with nothing in it, never an error the page shows.
func TestPluginChangesRoute(t *testing.T) {
	var body atomic.Value
	body.Store(`{"@magpie-community/opencode-agy-cli-auth":[{"version":"0.1.176","date":"2026-11-30","text":"a resumed session's folder is kept"}],"@magpie-community/other":[{"version":"1.0.0","text":"x"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/changes.json" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body.Load().(string)))
	}))
	defer srv.Close()
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	get := func(path string) map[string][]plugin.Change {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		var v struct{ Changes map[string][]plugin.Change }
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.Changes == nil {
			t.Fatalf("%s: %v %s", path, err, rec.Body)
		}
		return v.Changes
	}

	restore := plugin.ChangesAtForTest(srv.URL)
	got := get("/api/plugins/changes?names=@magpie-community/opencode-agy-cli-auth,,@magpie-community/not-there")
	if l := got["@magpie-community/opencode-agy-cli-auth"]; len(got) != 1 || len(l) != 1 || l[0].Version != "0.1.176" || l[0].Date != "2026-11-30" {
		t.Errorf("agy-cli's changes: %+v", got)
	}
	if got := get("/api/plugins/changes"); len(got) != 0 {
		t.Errorf("no names: %+v", got)
	}
	restore()

	body.Store("<html>a captive portal</html>")
	defer plugin.ChangesAtForTest(srv.URL)()
	if got := get("/api/plugins/changes?names=@magpie-community/opencode-agy-cli-auth"); len(got) != 0 {
		t.Errorf("a file that isn't one: %+v, want no notes", got)
	}
}
