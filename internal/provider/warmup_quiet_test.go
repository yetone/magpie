package provider

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// quietRun runs warmNow every five minutes from start to end with the hours
// span in which no window is started on its reset, and says when each
// request went, and to whom. windows gives an account's as they stand at
// now, sent the time of its last request (zero before one).
func quietRun(t *testing.T, span, which string, ats []string, start, end time.Time, windows func(now, sent time.Time) []QuotaWindow) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codex-warmup.json")
	f := &fakeWarm{errs: map[string]error{}}
	w := f.warmer(path)
	w.quiet = func(now time.Time) bool { return settings.InClockSpan(span, now) }
	var got []string
	var sent time.Time
	for now := start; now.Before(end); now = now.Add(5 * time.Minute) {
		f.now, f.sent = now, nil
		f.ws = map[string][]QuotaWindow{"a@example.com": windows(now, sent)}
		w.warmNow(t.Context(), which, ats)
		if len(f.sent) > 0 {
			sent = now
			got = append(got, now.Format("02 15:04"))
		}
	}
	return strings.Join(got, ",")
}

// fysly on X: the five-hour window that ran out at three in the morning was
// started again at once, and was over at eight, as the day began. With the
// hours from one to six it starts when they end, once; without them, or
// with a window that resets outside them, as it always did: at three, and
// again as that window is over at eight.
func TestWarmQuietHours(t *testing.T) {
	// a window reset at reset: used before it, unused after, running once
	// a request went
	five := func(reset time.Time) func(now, sent time.Time) []QuotaWindow {
		return func(now, sent time.Time) []QuotaWindow {
			switch {
			case !sent.IsZero():
				return []QuotaWindow{win("5 hours", fiveHours, 1, sent.Add(fiveHours))}
			case now.Before(reset):
				return []QuotaWindow{win("5 hours", fiveHours, 40, reset)}
			}
			return []QuotaWindow{win("5 hours", fiveHours, 0, now.Add(fiveHours))}
		}
	}
	weekly := func(reset time.Time) func(now, sent time.Time) []QuotaWindow {
		return func(now, sent time.Time) []QuotaWindow {
			switch {
			case !sent.IsZero():
				return []QuotaWindow{win("7 days", week, 1, sent.Add(week))}
			case now.Before(reset):
				return []QuotaWindow{win("7 days", week, 40, reset)}
			}
			return []QuotaWindow{win("7 days", week, 0, now.Add(week))}
		}
	}
	for _, c := range []struct {
		name, span, which string
		ats               []string
		windows           func(now, sent time.Time) []QuotaWindow
		want              string
	}{
		{"none set", "", "all", nil, five(at8(28, 3, 0)), "28 03:00,28 08:00"},
		{"in the hours", "01:00-06:00", "all", nil, five(at8(28, 3, 0)), "28 06:00"},
		{"as they begin", "03:00-06:00", "all", nil, five(at8(28, 3, 0)), "28 06:00"},
		{"as they end", "01:00-03:00", "all", nil, five(at8(28, 3, 0)), "28 03:00,28 08:00"},
		{"after them", "01:00-02:00", "all", nil, five(at8(28, 3, 0)), "28 03:00,28 08:00"},
		{"past midnight", "23:00-07:30", "all", nil, five(at8(28, 3, 0)), "28 07:30"},
		{"past midnight, the evening", "22:00-07:30", "all", nil, five(at8(27, 23, 0)), "28 07:30"},
		{"the weekly window", "01:00-06:00", "week", nil, weekly(at8(28, 3, 0)), "28 06:00"},
		// a time of day in the hours is one the user set: kept to
		{"a daily start in the hours", "01:00-09:00", "all", times("06:00"), five(at8(28, 3, 0)), "28 06:00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := quietRun(t, c.span, c.which, c.ats, at8(27, 21, 0), at8(28, 10, 0), c.windows); got != c.want {
				t.Fatalf("sent at %q, want %q", got, c.want)
			}
		})
	}
}

// A window the user started themselves in the hours isn't sent another
// request when they end.
func TestWarmQuietHoursUserStarted(t *testing.T) {
	got := quietRun(t, "01:00-06:00", "all", nil, at8(28, 0, 0), at8(28, 9, 0), func(now, _ time.Time) []QuotaWindow {
		switch {
		case now.Before(at8(28, 3, 0)):
			return []QuotaWindow{win("5 hours", fiveHours, 40, at8(28, 3, 0))}
		case now.Before(at8(28, 4, 30)):
			return []QuotaWindow{win("5 hours", fiveHours, 0, now.Add(fiveHours))}
		}
		return []QuotaWindow{win("5 hours", fiveHours, 7, at8(28, 9, 30))}
	})
	if got != "" {
		t.Fatalf("sent at %q to a window that runs", got)
	}
}

// The hours are the settings' as they stand, read on the clock they were
// set on, each agent its own.
func TestWarmQuietReadsSettings(t *testing.T) {
	testenv.Zone(t, time.UTC)
	claudeHome(t)
	codex := warmQuiet(settings.ClockCodexQuiet, func(s settings.Settings) string { return s.CodexWarmQuiet })
	claude := warmQuiet(settings.ClockClaudeQuiet, func(s settings.Settings) string { return s.ClaudeWarmQuiet })
	at := time.Date(2026, 9, 28, 19, 0, 0, 0, time.UTC) // 03:00 the next day in Shanghai
	if codex(at) || claude(at) {
		t.Fatal("hours without any set")
	}
	s := settings.Load()
	s.CodexWarmQuiet, s.ClaudeWarmQuiet = "01:00-06:00", "01:00-06:00"
	s.ClockZones = map[string]string{settings.ClockCodexQuiet: "Asia/Shanghai"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if !codex(at) || claude(at) {
		t.Fatalf("at 03:00 in Shanghai, 19:00 here: codex %v, claude %v; want true, false", codex(at), claude(at))
	}
	if at = at.Add(9 * time.Hour); codex(at) || !claude(at) {
		t.Fatalf("at 12:00 in Shanghai, 04:00 here: codex %v, claude %v; want false, true", codex(at), claude(at))
	}
}

// The end of the hours is looked at as it comes, not up to five minutes
// later.
func TestWarmQuietOver(t *testing.T) {
	c := codexWarmer{}
	if c.quietOver(at8(28, 5, 59), at8(28, 6, 0)) {
		t.Fatal("over without hours")
	}
	c.quiet = func(now time.Time) bool { return settings.InClockSpan("01:00-06:00", now) }
	for _, x := range []struct {
		last, now time.Time
		want      bool
	}{
		{at8(28, 5, 59), at8(28, 6, 0), true},
		{at8(28, 5, 58), at8(28, 5, 59), false},
		{at8(28, 6, 0), at8(28, 6, 1), false},
		{time.Time{}, at8(28, 6, 0), false},
	} {
		if got := c.quietOver(x.last, x.now); got != x.want {
			t.Fatalf("%v → %v: %v, want %v", x.last, x.now, got, x.want)
		}
	}
}
