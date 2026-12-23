package provider

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// A plugin that knows when a window began says so (startsAt), and the
// card marks the time gone by from it: Command Code's Credits are a
// subscription's month, whose name and span tell no length
// (plugins#2849). A start that isn't before the reset says nothing, and a
// window without one is reckoned from its length as before.
func TestPluginWindowStart(t *testing.T) {
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	var u plugin.Usage
	// the first window is the commandcode plugin's own, from its real GOAT reply
	if err := json.Unmarshal([]byte(`{"windows":[
		{"name":"Credits","used":0.28,"display":"0.20 / 70.00 credits","amount":0.2,"limit":70,"unit":"credits","startsAt":"2026-09-28T16:16:42.000Z","resetsAt":"2026-10-28T16:16:42.000Z"},
		{"name":"Credits","used":5,"startsAt":"2026-10-28T16:16:42.000Z","resetsAt":"2026-10-28T16:16:42.000Z"},
		{"name":"5 hours","used":5,"startsAt":"2026-10-09T00:00:00.000Z","resetsAt":"2026-10-08T14:00:00.000Z"},
		{"name":"5 hours","used":5,"startsAt":"soon","resetsAt":"2026-10-08T14:00:00.000Z"},
		{"name":"Credits","used":5,"resetsAt":"2026-10-28T16:16:42.000Z"}]}`), &u); err != nil {
		t.Fatal(err)
	}
	q := quotaOfPlugin(SubscriptionQuota{Provider: "commandcode-plan", User: "a@x"}, u)
	ws := WithWindowStarts([]SubscriptionQuota{q}, now)[0].Windows
	fiveHours := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	for i, want := range []time.Time{time.Date(2026, 9, 28, 16, 16, 42, 0, time.UTC), {}, fiveHours, fiveHours, {}} {
		var got time.Time
		if ws[i].StartsAt != nil {
			got = *ws[i].StartsAt
		}
		if !got.Equal(want) {
			t.Errorf("window %d (%s) starts %v, want %v", i, ws[i].Name, got, want)
		}
	}
	// the menu bar's Pace goes by it too: ten of the month's thirty days
	// gone, all but a few hours, and almost nothing used
	if p, ok := q.Windows[0].Pace(now, now); !ok || p < -33 || p > -32 {
		t.Errorf("pace %v, %v; want about -32.4", p, ok)
	}
	if p, ok := q.Windows[4].Pace(now, now); ok {
		t.Errorf("a window of no known start has a pace: %v", p)
	}
}
