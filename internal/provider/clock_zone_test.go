package provider

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// clockZoneSet saves zone as the one key's time of day was typed in ("" none).
func clockZoneSet(t *testing.T, key, zone string) {
	t.Helper()
	s := settings.Load()
	s.ClockZones = nil
	if zone != "" {
		s.ClockZones = map[string]string{key: zone}
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// plugins#1346 (wenruoa): magpie in a UTC container, its user in UTC+8.
// The check-in time 09:00 typed in the browser in Asia/Shanghai is 01:00
// UTC, not 09:00 UTC (17:00 for them). With no zone kept, every time set
// before zones were, it stays on the computer's clock.
func TestCheckinAtInItsZone(t *testing.T) {
	testenv.Zone(t, time.UTC) // the container's clock
	for _, tc := range []struct {
		name, zone string
		want       time.Time // the gate for Beijing 11-05
	}{
		{"typed in Shanghai", "Asia/Shanghai", time.Date(2026, 11, 5, 1, 0, 0, 0, time.UTC)},
		{"no zone kept", "", time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claudeHome(t)
			checkinAtSet(t, "09:00")
			clockZoneSet(t, settings.ClockCheckin, tc.zone)
			// Beijing 11-05 08:30, and its day's start (11-04 16:00 UTC)
			now := time.Date(2026, 11, 5, 0, 30, 0, 0, time.UTC)
			if got := checkinGate(now, ""); !got.Equal(tc.want) {
				t.Fatalf("gate %s, want %s", got.UTC().Format(time.RFC3339), tc.want.Format(time.RFC3339))
			}
			// and the loop asks then, each day
			calls := 0
			at := now
			c := pluginCheckinClaims("fakeco", nil, &at, &calls).checkiner(func() time.Time { return at })
			asked := loopAsks(t, c, &at, now, 3)
			if len(asked) < 3 {
				t.Fatalf("asked %v", asked)
			}
			for _, a := range asked {
				if got := a.UTC().Format("15:04"); got != tc.want.Format("15:04") {
					t.Fatalf("asked at %s UTC, want %s: %v", got, tc.want.Format("15:04"), asked)
				}
			}
		})
	}
}

// The warm-ups' times of day, the ones for all and an account's own, are
// read in the zone each was typed in: 06:00 in Shanghai starts the window
// at 22:00 UTC the day before, an account's own 09:00 in New York (summer) at 13:00
// UTC; with none kept, on now's clock as before.
func TestWarmAtInItsZone(t *testing.T) {
	testenv.Zone(t, time.UTC)
	for _, tc := range []struct {
		name  string
		zones map[string]string
		want  string // UTC times sent at
	}{
		{"zones kept", map[string]string{settings.ClockCodexWarm: "Asia/Shanghai", settings.ClockCodexWarmOf("B@example.com"): "America/New_York"},
			"13:00 b@example.com,22:00 a@example.com"},
		{"none kept", nil, "06:00 a@example.com,09:00 b@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claudeHome(t)
			s := settings.Load()
			s.CodexWarmAts = []string{"06:00"}
			s.CodexWarmAtOf = map[string]string{"b@example.com": "09:00"}
			s.ClockZones = tc.zones
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "codex-warmup.json")
			f := &fakeWarm{errs: map[string]error{}}
			w := f.warmer(path)
			w.ownAt, w.zone = codexWarmAtOf, warmZone(settings.ClockCodexWarm, settings.ClockCodexWarmOf)
			var got []string
			start := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
			for now := start; now.Before(start.Add(24 * time.Hour)); now = now.Add(5 * time.Minute) {
				f.now, f.sent = now, nil
				f.ws = map[string][]QuotaWindow{
					"a@example.com": {win("5 hours", fiveHours, 0, now.Add(fiveHours))},
					"b@example.com": {win("5 hours", fiveHours, 0, now.Add(fiveHours))},
				}
				w.warmNow(t.Context(), "", s.CodexWarmAts)
				for _, u := range f.sent {
					got = append(got, now.Format("15:04")+" "+u)
				}
			}
			if g := strings.Join(got, ","); g != tc.want {
				t.Fatalf("sent %s, want %s", g, tc.want)
			}
		})
	}
}

// warmLook looks as a time of day comes on the clock it was set on: an
// account's own 09:00 in Shanghai at 01:00 UTC, not at 09:00 UTC.
func TestWarmLookInItsZone(t *testing.T) {
	shanghai, _ := time.LoadLocation("Asia/Shanghai")
	dayNow := func(user string, now time.Time) time.Time {
		if user == "a@x" {
			return now.In(shanghai)
		}
		return now
	}
	own := map[string]string{"a@x": "09:00"}
	at := func(h, m int) time.Time { return time.Date(2026, 9, 28, h, m, 0, 0, time.UTC) }
	// two minutes since the last look, under codexWarmEvery: only a
	// time of day coming has it look
	if !warmLook("", nil, own, false, at(0, 58), at(1, 0), dayNow) {
		t.Fatal("01:00 UTC, 09:00 in Shanghai, didn't look")
	}
	if warmLook("", nil, own, false, at(8, 58), at(9, 0), dayNow) {
		t.Fatal("looked near 09:00 UTC, which is no time of day set")
	}
}
