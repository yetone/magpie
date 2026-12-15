package provider

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// DD on Discord: several Claude accounts, each to start its 5-hour window
// at a time of its own, so one starts as another runs out, as a ChatGPT
// account can (#957). An account's own time is kept by its name in lower
// case, as 06:00 whichever way it came, with the zone it was set in; ""
// follows the time for all again; one that isn't a time is refused.
func TestSetClaudeWarmAt(t *testing.T) {
	azureHome(t)
	const zone = "Pacific/Kiritimati" // +14, never the test machine's own
	if err := SetClaudeWarmAt("A@Example.com ", "9:00", zone); err != nil {
		t.Fatal(err)
	}
	if err := SetClaudeWarmAt("b@example.com", "OFF", ""); err != nil {
		t.Fatal(err)
	}
	if at, ok := ClaudeWarmAtOf("a@example.com"); !ok || at != "09:00" {
		t.Fatalf("a: %q %v", at, ok)
	}
	if got := claudeWarmAtOf(); len(got) != 2 || got["a@example.com"] != "09:00" || got["b@example.com"] != "" {
		t.Fatalf("own times %v", got)
	}
	if _, ok := CodexWarmAtOf("a@example.com"); ok {
		t.Fatal("a Claude account's time set a ChatGPT account's")
	}
	// the warm-up reads it, in its zone
	w := claudeWarmer(nil)
	if own := w.owned(); own["a@example.com"] != "09:00" {
		t.Fatalf("the Claude warm-up reads own times %v", own)
	}
	if loc := w.zone("a@example.com"); loc.String() != zone {
		t.Fatalf("a's time read in %v, want %s", loc, zone)
	}
	if err := SetClaudeWarmAt("a@example.com", "nine", ""); err == nil {
		t.Fatal("nine taken")
	}
	if err := SetClaudeWarmAt("a@example.com", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := ClaudeWarmAtOf("a@example.com"); ok {
		t.Fatal("still its own")
	}
	if err := SetClaudeWarmAt("b@example.com", "", ""); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.ClaudeWarmAtOf != nil || len(s.ClockZones) != 0 {
		t.Fatalf("kept %v %v", s.ClaudeWarmAtOf, s.ClockZones)
	}
	if err := SetClaudeWarmAt(" ", "06:00", ""); err == nil {
		t.Fatal("no account taken")
	}
}

// An account with a time of its own is started then, the others at the
// time for all.
func TestClaudeOwnWarmAtStartsItsWindowThen(t *testing.T) {
	day := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	now := day.Add(6 * time.Hour)
	five := []QuotaWindow{{Name: "5 hours", Span: fiveHours}, {Name: "7 days", Span: week}}
	var sent []string
	w := codexWarmer{path: filepath.Join(t.TempDir(), "w.json"), now: func() time.Time { return now },
		usage: func(context.Context) map[string]SubscriptionQuota {
			return map[string]SubscriptionQuota{"a@x": {Windows: five}, "b@x": {Windows: five}}
		},
		send:   func(_ context.Context, u string) error { sent = append(sent, u); return nil },
		expect: claudeWindowsExpected, ownAt: func() map[string]string { return map[string]string{"b@x": "11:00"} },
		zone: func(string) *time.Location { return time.UTC }}
	w.warmNow(context.Background(), "", []string{"06:00"})
	if strings.Join(sent, ",") != "a@x" {
		t.Fatalf("at 06:00 sent %v, want a alone", sent)
	}
	now = day.Add(11 * time.Hour)
	w.warmNow(context.Background(), "", []string{"06:00"})
	if strings.Join(sent, ",") != "a@x,b@x" {
		t.Fatalf("at 11:00 sent %v, want b then", sent)
	}
}

// A Claude account removed takes its own warm-up time and its zone with
// it, or it is listed under Warm up for good, as Codex's was (visamzh on
// X); another account's stays.
func TestForgetClaudeAccountDropsItsWarmAt(t *testing.T) {
	_, side := claudeAuthFixture(t, "")
	const zone = "Pacific/Kiritimati"
	for _, u := range []string{side.User, "own@example.com"} {
		if err := SetClaudeWarmAt(u, "09:00", zone); err != nil {
			t.Fatal(err)
		}
	}
	if err := ForgetLogin("claude", strings.ToUpper(side.User)); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	if len(s.ClaudeWarmAtOf) != 1 || s.ClaudeWarmAtOf["own@example.com"] != "09:00" {
		t.Errorf("own warm-up times: %v", s.ClaudeWarmAtOf)
	}
	if _, ok := s.ClockZones[settings.ClockClaudeWarmOf(side.User)]; ok || s.ClockZones[settings.ClockClaudeWarmOf("own@example.com")] != zone {
		t.Errorf("zones: %v", s.ClockZones)
	}
}
