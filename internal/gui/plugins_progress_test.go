package gui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The page's Update all asks how far it has gone while it runs, and gets
// done of total in plugins (chen on Discord); 0 of 0 when none runs.
func TestPluginsProgressRoute(t *testing.T) {
	old := updateProgress
	t.Cleanup(func() { updateProgress = old })
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	for _, c := range []struct {
		done, total int
		want        string
	}{{3, 9, `{"done":3,"total":9}`}, {0, 0, `{"done":0,"total":0}`}} {
		updateProgress = func() (int, int) { return c.done, c.total }
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/plugins/progress", nil))
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if got := rec.Body.String(); got != c.want && got != c.want+"\n" {
			t.Fatalf("GET /api/plugins/progress at %d of %d = %s, want %s", c.done, c.total, got, c.want)
		}
	}
}
