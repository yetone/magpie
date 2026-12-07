package provider

import (
	"reflect"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// The credits a card used each day are counted on the days of this
// magpie's zone (Settings › Usage › Advanced › Time zone), which the
// card's bars and its "today" are drawn in (tzshim.js): on a computer in
// Los Angeles set to Asia/Shanghai, a reading at 09:00 in Shanghai went
// under the computer's day before, and today's read nothing (JackyFill on
// X, the Routing page's sibling). With none set, the computer's days, as
// before. The computer's zone and the readings' times are held.
func TestDailyCreditsInTheZoneSet(t *testing.T) {
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Skip(err)
	}
	// 00:30 and 01:00 UTC on Dec 7: Dec 7 in Shanghai, Dec 6 in Los Angeles
	first := time.Date(2026, 12, 7, 0, 30, 0, 0, time.UTC)
	for _, c := range []struct{ set, day string }{
		{"Asia/Shanghai", "2026-12-07"},
		{"", "2026-12-06"},
	} {
		t.Run(c.set, func(t *testing.T) {
			testenv.SetHome(t, t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			testenv.Zone(t, la)
			s := settings.Load()
			s.TimeZone = c.set
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			noteDailyCredits([]SubscriptionQuota{wbCard("workbuddy", "李雷", 100, 5600)}, first)
			noteDailyCredits([]SubscriptionQuota{wbCard("workbuddy", "李雷", 112.5, 5600)}, first.Add(30*time.Minute))
			got := withDailyCredits([]SubscriptionQuota{wbCard("workbuddy", "李雷", 112.5, 5600)}, first.Add(time.Hour))
			want := &DailyCredits{Since: c.day, Days: []DayCredits{{c.day, 12.5}}, Window: "Credits"}
			if d := dailyOf(t, got, "李雷"); !reflect.DeepEqual(d, want) {
				t.Errorf("days: %+v, want %+v", d, want)
			}
		})
	}
}
