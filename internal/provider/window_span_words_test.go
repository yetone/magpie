package provider

import (
	"testing"
	"time"
)

// TestWindowLengthFromItsWords: a window that tells a reset but no span
// gets its length from its name in the words plugins use: a period with
// no number ("Month", as OpenKodo 0.3.4 named its plan's) or one in Chinese or
// Japanese (qwen-token-plan-cookie's "5 小时", "每周", "每月"). Before,
// only "5 hours", "7d" and "…ly" were read, so those windows had no start,
// no Pace number and no time-gone tick (ilren3km18ao on X).
func TestWindowLengthFromItsWords(t *testing.T) {
	const (
		hour  = time.Hour
		day   = 24 * hour
		week  = 7 * day
		month = 30 * day
	)
	for name, want := range map[string]time.Duration{
		"Month": month, "month": month, "Monthly": month, "Per day": day, "Requests / day": day,
		"Hourly": hour, "Week": week, "Plan · Month": month,
		"5 小时": 5 * hour, "5小时": 5 * hour, "5 小時": 5 * hour, "5時間": 5 * hour, "7 天": week,
		"1 个月": month, "1か月": month, "2 周": 2 * week,
		"每月": month, "本月": month, "每月免费基础包": month, "今月": month, "月間": month,
		"每周": week, "本週": week, "今週": week, "每日积分发放": day, "每天": day, "毎日": day,
		"每小时": hour,
		// these say no length: left unknown, as before
		"Plan": 0, "Credits": 0, "Today's bonus": 0, "Weekend credits": 0, "Mondays": 0,
		"12月31日到期": 0, "积分": 0, "Coding Plan": 0, "Pay as you go": 0,
	} {
		if got := windowSpan(QuotaWindow{Name: name}); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
	// what the vendor says still comes first
	if got := windowSpan(QuotaWindow{Name: "每月", Span: 5 * hour}); got != 5*hour {
		t.Errorf("span told: %v", got)
	}
}

// TestPluginMonthByItsNameHasAPace: a plugin's month told with its reset
// and no span, as OpenKodo 0.3.4's "Month" or qwen-token-plan-cookie's "每月", gets
// a start a month before its reset, so the Usage card and the menu bar
// have its Pace number as they have the 5 hours' and the week's.
func TestPluginMonthByItsNameHasAPace(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	q := pluginWindowsCard(t, "fake", "a@fake", `[
		{"name":"5 hours","used":10,"span":18000,"resetsAt":"2026-12-15T14:00:00Z"},
		{"name":"Month","used":80,"resetsAt":"2027-01-01T00:00:00Z"},
		{"name":"每月","used":20,"resetsAt":"2027-01-01T00:00:00Z"},
		{"name":"Plan","used":50,"resetsAt":"2027-01-01T00:00:00Z"}]`)
	ws := WithWindowStarts([]SubscriptionQuota{q}, now)[0].Windows
	dec1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, i := range []int{1, 2} {
		if ws[i].StartsAt == nil || !ws[i].StartsAt.Equal(dec1) {
			t.Errorf("%s: start %v, want %v", ws[i].Name, ws[i].StartsAt, dec1)
		}
	}
	// 14.5 of December's 31 days gone by: 80% used is over an even pace, 20% under
	if p, ok := ws[1].Pace(now, now); !ok || p <= 30 || p >= 35 {
		t.Errorf("Month pace %v %v", p, ok)
	}
	if p, ok := ws[2].Pace(now, now); !ok || p >= -25 || p <= -30 {
		t.Errorf("每月 pace %v %v", p, ok)
	}
	if got := WithWindowPeriods([]SubscriptionQuota{q})[0].Windows[1].Period; got != int64(30*24*3600) {
		t.Errorf("Month period %d", got)
	}
	// a window whose name and plugin say no length has none made up
	if ws[3].StartsAt != nil {
		t.Errorf("Plan given a start %v", ws[3].StartsAt)
	}
	if _, ok := ws[3].Pace(now, now); ok {
		t.Error("Plan given a pace")
	}
}
