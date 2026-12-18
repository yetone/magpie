package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The sidebar's plugin pages are listed in the order they were dragged to
// (0lVeer on X), and a save of the Settings page leaves that order be.
func TestPluginPagesArrangeKept(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	post("/api/plugin-pages/arrange", `{"order":["plugin-b"," plugin-b","plugin-a"]}`)
	want := []string{"plugin-b", "plugin-a"}
	if got := settings.Load().PluginPageOrder; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	post("/api/settings", `{"theme":"dark"}`)
	if got := settings.Load().PluginPageOrder; !slices.Equal(got, want) {
		t.Fatalf("a Settings save left %v, want %v", got, want)
	}
}

// A drag made while a plugin is removed or off, so its page isn't in the
// sidebar to be sent, keeps that page's place: installed again (chen on
// Discord) its tab is back after the one it followed, not last.
func TestPluginPagesArrangeKeepsAbsentPages(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	post := func(body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/plugin-pages/arrange", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	post(`{"order":["plugin-a","plugin-b","plugin-c","plugin-d"]}`)
	// b removed, d turned off: c dragged to the top, d after it still
	post(`{"order":["plugin-c","plugin-a"]}`)
	want := []string{"plugin-c", "plugin-d", "plugin-a", "plugin-b"}
	if got := settings.Load().PluginPageOrder; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	// every page back, and a dragged to the end: what is sent is the order
	post(`{"order":["plugin-c","plugin-b","plugin-d"," plugin-a"]}`)
	want = []string{"plugin-c", "plugin-b", "plugin-d", "plugin-a"}
	if got := settings.Load().PluginPageOrder; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	// a page first in the order before, gone, stays first
	post(`{"order":["plugin-d","plugin-b","plugin-a"]}`)
	want = []string{"plugin-c", "plugin-d", "plugin-b", "plugin-a"}
	if got := settings.Load().PluginPageOrder; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

// The sidebar's Plugins group folded under its heading (chen on Discord)
// is kept in settings.json, where a Docker image pulled again on the same
// /config, or another browser, finds it: boot.js hands it to the first
// paint, and a save of the Settings page leaves it be.
func TestPluginPagesFoldKept(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	post := func(path, body string, code int) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
	}
	boot := func() string {
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	if strings.Contains(boot(), "navFolded") {
		t.Fatalf("open by default, but boot.js = %s", boot())
	}
	post("/api/plugin-pages/fold", `{}`, http.StatusBadRequest)
	post("/api/nav/fold", `{"group":"plugins"}`, http.StatusBadRequest)
	for _, tc := range []struct {
		path, body string
		folded     bool
	}{
		{"/api/nav/fold", `{"group":"plugins","folded":true}`, true},
		{"/api/settings", `{"theme":"dark"}`, true},
		{"/api/plugin-pages/arrange", `{"order":["plugin-a"]}`, true},
		{"/api/nav/fold", `{"group":"plugins","folded":false}`, false},
		{"/api/settings", `{"theme":"light"}`, false},
		// a window from before nav/fold
		{"/api/plugin-pages/fold", `{"folded":true}`, true},
		{"/api/plugin-pages/fold", `{"folded":false}`, false},
	} {
		post(tc.path, tc.body, http.StatusOK)
		if got := settings.Load().PluginPagesFolded; got != tc.folded {
			t.Fatalf("%s %s: folded %v, want %v", tc.path, tc.body, got, tc.folded)
		}
		if b := boot(); strings.Contains(b, `"navFolded":["plugins"]`) != tc.folded {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
}

// The sidebar's Work, Models, Insights and Extend fold under their
// headings as Plugins does (chen in #help, 12-06), each kept in
// settings.json by nav/fold: boot.js lists the folded groups, Plugins'
// with them, in the sidebar's order, for the first paint, a save of the
// Settings page leaves them be, and a group magpie has none of is
// turned away.
func TestNavFoldKept(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	post := func(path, body string, code int) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
	}
	boot := func() string {
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
		return rec.Body.String()
	}
	for _, bad := range []string{`{"group":"settings","folded":true}`, `{"group":"","folded":true}`, `{"group":"models"}`, `{"folded":true}`, `nope`} {
		post("/api/nav/fold", bad, http.StatusBadRequest)
	}
	if s := settings.Load(); len(s.NavFolded) > 0 || s.PluginPagesFolded {
		t.Fatalf("a bad body kept %v %v", s.NavFolded, s.PluginPagesFolded)
	}
	for _, tc := range []struct {
		path, body string
		kept       []string
		boot       string
	}{
		{"/api/nav/fold", `{"group":"insights","folded":true}`, []string{"insights"}, `"navFolded":["insights"]`},
		{"/api/nav/fold", `{"group":"work","folded":true}`, []string{"insights", "work"}, `"navFolded":["work","insights"]`},
		{"/api/nav/fold", `{"group":"work","folded":true}`, []string{"insights", "work"}, `"navFolded":["work","insights"]`},
		{"/api/nav/fold", `{"group":"plugins","folded":true}`, []string{"insights", "work"}, `"navFolded":["work","insights","plugins"]`},
		{"/api/settings", `{"theme":"dark"}`, []string{"insights", "work"}, `"navFolded":["work","insights","plugins"]`},
		{"/api/nav/fold", `{"group":"insights","folded":false}`, []string{"work"}, `"navFolded":["work","plugins"]`},
		{"/api/nav/fold", `{"group":"plugins","folded":false}`, []string{"work"}, `"navFolded":["work"]`},
		{"/api/nav/fold", `{"group":"work","folded":false}`, nil, ``},
	} {
		post(tc.path, tc.body, http.StatusOK)
		if got := settings.Load().NavFolded; !slices.Equal(got, tc.kept) {
			t.Fatalf("%s %s: kept %q, want %q", tc.path, tc.body, got, tc.kept)
		}
		b := boot()
		if tc.boot == "" && strings.Contains(b, "navFolded") || tc.boot != "" && !strings.Contains(b, tc.boot) {
			t.Fatalf("%s %s: boot.js = %s, want %s", tc.path, tc.body, b, tc.boot)
		}
	}
	if raw, _ := os.ReadFile(settings.Path()); strings.Contains(string(raw), "navFolded") {
		t.Fatalf("every group open, settings.json still names them: %s", raw)
	}
}
