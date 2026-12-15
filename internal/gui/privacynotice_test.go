package gui

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The privacy notice (coldin04, Lovislexus and niyezaimenglima on X) is
// shown once to everyone a release sends something for, through the
// window's own handlers: /api/state says privacyNotice; its switches are
// Privacy's settings, each changed alone; Got it keeps it gone for good;
// and where nothing is sent (a build from source, DO_NOT_TRACK,
// MAGPIE_NO_STATS, Count me as a user off) it never shows.
func TestPrivacyNoticeOnceWhereSomethingIsSent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, k := range []string{"DO_NOT_TRACK", "MAGPIE_NO_STATS", "MAGPIE_STATS_HOST"} {
		t.Setenv(k, "")
	}
	was := Version
	t.Cleanup(func() { Version = was })
	Version = "0.1.5000" // a release

	h := Handler(nil, nil)
	shows := func() bool {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
		if rec.Code != 200 {
			t.Fatalf("state: %d %s", rec.Code, rec.Body)
		}
		var s stateJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s.PrivacyNotice
	}
	post := func(body string) map[string]bool {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/privacy-notice", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("privacy-notice %s: %d %s", body, rec.Code, rec.Body)
		}
		var out map[string]bool
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// a new user, and one upgraded with settings of their own: shown
	if !shows() {
		t.Fatal("a release that sends the day's event shows no privacy notice")
	}
	s := settings.Load()
	s.Theme = "dark"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if !shows() {
		t.Fatal("an upgraded user's settings hid the notice: everyone sees it once")
	}

	// where nothing is sent it never shows
	for _, c := range []struct{ name, key, val, version string }{
		{"a build from source", "", "", "0.1.5000-3-gabc1234"},
		{"a dirty build", "", "", "0.1.5000-dirty"},
		{"DO_NOT_TRACK", "DO_NOT_TRACK", "1", "0.1.5000"},
		{"MAGPIE_NO_STATS", "MAGPIE_NO_STATS", "1", "0.1.5000"},
	} {
		Version = c.version
		if c.key != "" {
			t.Setenv(c.key, c.val)
		}
		if shows() {
			t.Errorf("%s sends nothing, but the notice shows", c.name)
		}
		if c.key != "" {
			t.Setenv(c.key, "")
		}
	}
	Version = "0.1.5000"

	// its switches are Privacy's settings, each changed alone; other
	// settings stay as they were
	if got := post(`{"noUsageStats":true}`); !got["noUsageStats"] || got["noStats"] || got["privacyNoticeSeen"] {
		t.Fatalf("noUsageStats on: %v", got)
	}
	if s := settings.Load(); !s.NoUsageStats || s.NoStats || s.Theme != "dark" {
		t.Fatalf("settings after noUsageStats: noStats %v noUsageStats %v theme %q", s.NoStats, s.NoUsageStats, s.Theme)
	}
	if got := post(`{"noStats":true}`); !got["noStats"] || !got["noUsageStats"] {
		t.Fatalf("noStats on: %v", got)
	}
	if shows() {
		t.Error("Count me as a user off sends nothing, but the notice shows")
	}
	if got := post(`{"noStats":false,"noUsageStats":false}`); got["noStats"] || got["noUsageStats"] {
		t.Fatalf("both back on: %v", got)
	}
	if !shows() {
		t.Fatal("a switch is not a dismissal: turned back on, the notice is still owed")
	}

	// Got it: gone, and a save through Settings (which doesn't send the
	// field) keeps it gone
	if got := post(`{"seen":true}`); !got["privacyNoticeSeen"] {
		t.Fatalf("seen: %v", got)
	}
	if shows() {
		t.Fatal("the notice shows after Got it")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"light"}`)))
	if rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	if shows() {
		t.Fatal("a save from Settings brought the dismissed notice back")
	}
	if s := settings.Load(); !s.PrivacyNoticeSeen || s.Theme != "light" {
		t.Fatalf("after Settings' save: seen %v theme %q", s.PrivacyNoticeSeen, s.Theme)
	}
}
