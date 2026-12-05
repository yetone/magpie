package gui

import (
	"net/http"
	"net/http/httptest"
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
	if strings.Contains(boot(), "pluginPagesFolded") {
		t.Fatalf("open by default, but boot.js = %s", boot())
	}
	post("/api/plugin-pages/fold", `{}`, http.StatusBadRequest)
	for _, tc := range []struct {
		path, body string
		folded     bool
	}{
		{"/api/plugin-pages/fold", `{"folded":true}`, true},
		{"/api/settings", `{"theme":"dark"}`, true},
		{"/api/plugin-pages/arrange", `{"order":["plugin-a"]}`, true},
		{"/api/plugin-pages/fold", `{"folded":false}`, false},
		{"/api/settings", `{"theme":"light"}`, false},
	} {
		post(tc.path, tc.body, http.StatusOK)
		if got := settings.Load().PluginPagesFolded; got != tc.folded {
			t.Fatalf("%s %s: folded %v, want %v", tc.path, tc.body, got, tc.folded)
		}
		if b := boot(); strings.Contains(b, `"pluginPagesFolded":true`) != tc.folded {
			t.Fatalf("%s %s: boot.js = %s", tc.path, tc.body, b)
		}
	}
}
