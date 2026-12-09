package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Show window when magpie opens is set by its own route, in settings.json
// for the next start; a save of the Settings page, even one that sends
// it, keeps it as it is.
func TestSettingsOpenWindow(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	handler := Handler(nil, nil)
	if settings.Load().OpenInTray {
		t.Fatal("a new install opens in the tray alone")
	}
	for _, tc := range []struct {
		path, body string
		tray       bool
	}{
		{"/api/settings/open-window", `{"on":false}`, true},
		{"/api/settings", `{"theme":"light"}`, true},
		{"/api/settings", `{"theme":"light","openInTray":false}`, true},
		{"/api/settings/open-window", `{"on":true}`, false},
		{"/api/settings", `{"theme":"dark","openInTray":true}`, false},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
		if s := settings.Load(); s.OpenInTray != tc.tray {
			t.Fatalf("%s %s: OpenInTray %v, want %v", tc.path, tc.body, s.OpenInTray, tc.tray)
		}
		if strings.Contains(rec.Body.String(), `"openInTray":true`) != tc.tray {
			t.Fatalf("%s %s: answered %s, want openInTray=%v", tc.path, tc.body, rec.Body, tc.tray)
		}
	}
	// a body without "on" changes nothing
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/open-window", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("{}: %d %s", rec.Code, rec.Body)
	}
}
