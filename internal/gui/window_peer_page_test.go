//go:build !nogui

package gui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// The app's own address answers the app's own page alone: not an artifact's
// window, nor another magpie's, and in the main window no write without the
// key only the app's page can read.
func TestAppAddressAnswersItsOwnPageOnly(t *testing.T) {
	assets := appAssets(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"kept"`)
		if r.Header.Get("If-None-Match") != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		io.WriteString(w, "<html><head><title>magpie</title></head></html>")
	}))
	app := assets.Middleware(assets.Handler)
	ask := func(window, method, path, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-None-Match", `"kept"`)
		if path != "/" {
			r.Header.Del("If-None-Match")
		}
		if window != "" {
			r.Header.Set(windowNameHeader, window)
		}
		if key != "" {
			r.Header.Set(windowKeyHeader, key)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	page := ask("main", "GET", "/", "")
	m := regexp.MustCompile(`"` + windowKeyHeader + `", "([A-Z2-7]{26})"`).FindStringSubmatch(page.Body.String())
	if page.Code != 200 || m == nil || !strings.Contains(page.Body.String(), "<title>magpie") {
		t.Fatalf("the page has no key: %d %s", page.Code, page.Body)
	}
	if h := page.Header(); h.Get("ETag") != "" || h.Get("Cache-Control") != "no-store" || h.Get("Content-Security-Policy") != "frame-ancestors 'none'" {
		t.Errorf("the page with a key is kept, or framed: %v", h)
	}
	key := m[1]
	if p := ask("skydive", "GET", "/plugins/skydive/window.html?at=1", ""); p.Code != 200 || !strings.Contains(p.Body.String(), key) || p.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Skydive's window has no key, or keeps it: %d %s %v", p.Code, p.Body, p.Header())
	}
	if p := ask("main", "GET", "/plugins/skydive/page.html", ""); strings.Contains(p.Body.String(), key) {
		t.Error("the key is in more than the app's own pages")
	}
	for _, c := range []struct {
		window, method, path, key string
		want                      int
	}{
		{"panel", "GET", "/?mode=panel", "", 200},
		{"main", "GET", "/api/state", "", 200},
		{"main", "POST", "/api/settings", key, 200},
		{"panel", "POST", "/wails/runtime", key, 200},
		{"skydive", "GET", "/api/skydive", "", 200},
		{"skydive", "POST", "/api/skydive/do", key, 200},
		{"skydive", "POST", "/api/skydive/do", "", 403},
		{"main", "POST", "/api/settings", "", 403},
		{"main", "POST", "/wails/runtime", "", 403},
		{"main", "POST", "/wails/runtime", key[1:] + "A", 403},
		{"panel", "DELETE", "/api/settings", "", 403},
		{"main", "OPTIONS", "/api/settings", "", 403},
		{"artifact-abc", "GET", "/", "", 403},
		{"artifact-abc", "GET", "/api/state", "", 403},
		{"artifact-abc", "POST", "/api/settings", key, 403},
		{"remote", "POST", "/wails/runtime", key, 403},
		{"", "POST", "/wails/runtime", key, 403},
	} {
		if w := ask(c.window, c.method, c.path, c.key); w.Code != c.want {
			t.Errorf("%s %s from window %q with key %q: %d, want %d", c.method, c.path, c.window, c.key, w.Code, c.want)
		}
	}
}
