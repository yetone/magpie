//go:build !nogui

package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// plugins#1346's sibling: the daily summary's time, typed in Shanghai
// while magpie runs in UTC, is pushed at 21:00 Shanghai (13:00 UTC), and
// its day is Shanghai's. With no zone kept, at 21:00 UTC as before.
func TestBarkDailyInItsZone(t *testing.T) {
	barkSandbox(t)
	testenv.Zone(t, time.UTC)
	build := func() (string, string) { return "t", "b" }
	ok := func(string, string) error { return nil }
	for _, tc := range []struct {
		name  string
		zones map[string]string
		at    time.Time // UTC
	}{
		{"typed in Shanghai", map[string]string{settings.ClockBarkDaily: "Asia/Shanghai"}, time.Date(2026, 11, 11, 13, 0, 0, 0, time.UTC)},
		{"no zone kept", nil, time.Date(2026, 11, 11, 21, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &barkDaily{path: filepath.Join(t.TempDir(), "bark-daily.json")}
			s := settings.Settings{BarkKey: "k", BarkDaily: "21:00", ClockZones: tc.zones}
			var pushed []string
			for now := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC); now.Before(time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)); now = now.Add(time.Minute) {
				if d.step(now, s, build, ok) {
					pushed = append(pushed, now.Format(time.RFC3339))
				}
			}
			want := []string{tc.at.Format(time.RFC3339), tc.at.AddDate(0, 0, 1).Format(time.RFC3339)}
			if strings.Join(pushed, ",") != strings.Join(want, ",") {
				t.Fatalf("pushed at %v, want %v", pushed, want)
			}
		})
	}
}

// The routes the times are set on outside the Settings save keep the
// zone the page sends with them: Bark's daily time and a ChatGPT
// account's own warm-up time, and a Claude account's.
func TestTimeRoutesKeepTheZone(t *testing.T) {
	barkSandbox(t)
	testenv.Zone(t, time.UTC)
	call := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	call("/api/settings/bark", `{"key":"k","daily":"21:00","zone":"Asia/Shanghai"}`)
	call("/api/settings/codex-warm-at", `{"user":"A@example.com","at":"06:00","zone":"Asia/Shanghai"}`)
	call("/api/settings/claude-warm-at", `{"user":"C@example.com","at":"08:00","zone":"Asia/Tokyo"}`)
	s := settings.Load()
	if s.ClockIn(settings.ClockBarkDaily, time.Local).String() != "Asia/Shanghai" ||
		s.ClockIn(settings.ClockCodexWarmOf("a@example.com"), time.Local).String() != "Asia/Shanghai" ||
		s.ClockIn(settings.ClockClaudeWarmOf("c@example.com"), time.Local).String() != "Asia/Tokyo" || s.ClaudeWarmAtOf["c@example.com"] != "08:00" {
		t.Fatalf("zones kept: %v", s.ClockZones)
	}
	// set with no zone (an older page), each is on the computer's clock
	call("/api/settings/bark", `{"daily":"22:00"}`)
	if err := provider.SetCodexWarmAt("a@example.com", "07:00", ""); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetClaudeWarmAt("c@example.com", "07:00", ""); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.ClockZones != nil {
		t.Fatalf("zones kept: %v", s.ClockZones)
	}
}
