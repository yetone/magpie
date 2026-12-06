package provider

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// TestQuotaHistoryMonthStartsAMonthBefore (skytechfyh, plugins#1845): a
// Kiro account's credits reset on January 1 at 08:00 (UTC+8), a month's
// window said as 30 days. Its readings were kept as begun on December 2,
// 30 days before, so the Usage page's cycle began that morning, December
// 1's readings were left out, and the pace was fitted to a morning's use:
// "runs out December 15" at 4.5% of the month used in a day and a half.
// The cycle begins on December 1, as the meter's Bounds has it: for a new
// reading, for one kept before, and for one another computer syncs in.
func TestQuotaHistoryMonthStartsAMonthBefore(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cn := time.FixedZone("CST", 8*3600)
	reset := time.Date(2027, 1, 1, 8, 0, 0, 0, cn)
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) // 08:00 in UTC+8
	now := time.Date(2026, 12, 2, 13, 45, 0, 0, cn)
	credits := func(used float64) []SubscriptionQuota {
		return []SubscriptionQuota{{Provider: "kiro", Name: "Kiro", User: "a@corp", Windows: []QuotaWindow{
			{Name: "Credits", Used: used, ResetsAt: &reset, Span: 30 * 24 * time.Hour, Unit: "credits"},
		}}}
	}

	if start, _, _ := credits(0)[0].Windows[0].Bounds(now); !start.Equal(month) {
		t.Fatalf("the meter's month begins %v, want %v", start, month)
	}
	noteQuotaHistory(credits(4.51), now)
	pts := lineOf(t, QuotaHistories(time.Time{}, "kiro", ""), "a@corp", "Credits")
	if len(pts) != 1 || pts[0].Start == nil || !pts[0].Start.Equal(month) {
		t.Fatalf("a new reading's cycle = %+v, want it begun %v", pts, month)
	}

	// what an older magpie kept: begun 30 days before the reset; a week's
	// window beside it keeps its own start
	r := reset.UTC()
	old, week, weekStart := r.Add(-30*24*time.Hour), r.Add(-3*24*time.Hour), r.Add(-10*24*time.Hour)
	kept := quotaHist{
		"kiro|b@corp":  {"Credits": {{At: month.Add(2 * time.Hour), Left: 99.6, Start: &old, ResetsAt: &r}}},
		"codex|c@corp": {"Weekly": {{At: month.Add(2 * time.Hour), Left: 80, Start: &weekStart, ResetsAt: &week}}},
	}
	b, _ := json.Marshal(kept)
	if err := os.WriteFile(quotaHistPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	hs := QuotaHistories(time.Time{}, "", "")
	if p := lineOf(t, hs, "b@corp", "Credits"); !p[0].Start.Equal(month) {
		t.Fatalf("a kept reading's cycle begins %v, want %v", p[0].Start, month)
	}
	if p := lineOf(t, hs, "c@corp", "Weekly"); !p[0].Start.Equal(weekStart) {
		t.Fatalf("a week's start moved to %v", p[0].Start)
	}

	// synced in from another computer still on an older magpie
	other := quotaHist{"kiro|d@corp": {"Credits": {{At: month.Add(3 * time.Hour), Left: 99, Start: &old, ResetsAt: &r}}}}
	b, _ = json.Marshal(other)
	if err := MergeQuotaHistory(b, now); err != nil {
		t.Fatal(err)
	}
	var file quotaHist
	raw, _ := os.ReadFile(quotaHistPath())
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if p := file["kiro|d@corp"]["Credits"]; len(p) != 1 || !p[0].Start.Equal(month) {
		t.Fatalf("a synced reading's cycle = %+v, want it begun %v", p, month)
	}
}
