package provider

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// TestQuotaHistoryResetJitter: a vendor tells one window's reset a little
// differently from one reading to the next (Codex's moves by up to four
// minutes, Claude's between :59:00 and :00:00). A flat run whose last
// reading came after the reset its first told, while the vendor still
// said the window had not started again, is one cycle: kept as its first
// and last point, with no cycle break between them, so the Usage page
// draws the run as a line, not a lone dot and hours of nothing
// (shangyuan0818 on Discord: a ChatGPT 5-hour window with two hours
// missing). Values from a live history: Codex 5 hours read at 08:51:19
// with its reset at 13:51:18, then at 13:52:09 with it at 13:54:02.
func TestQuotaHistoryResetJitter(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	hm := func(h, m, s int) time.Time {
		return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second)
	}
	card := func(reset time.Time) SubscriptionQuota {
		return SubscriptionQuota{Provider: "codex", Name: "Codex", User: "a@x.com", Windows: []QuotaWindow{
			{Name: "5 hours", Used: 0, ResetsAt: &reset, Span: 5 * time.Hour},
		}}
	}
	reads := []struct{ at, reset time.Time }{
		{hm(8, 51, 19), hm(13, 51, 18)},
		{hm(9, 30, 0), hm(13, 51, 30)},
		{hm(11, 0, 0), hm(13, 52, 40)},
		{hm(13, 52, 9), hm(13, 54, 2)}, // after the first's reset, before its own
	}
	for _, r := range reads {
		noteQuotaHistory([]SubscriptionQuota{card(r.reset)}, r.at)
	}
	pts := lineOf(t, QuotaHistories(day, "", ""), "a@x.com", "5 hours")
	if len(pts) < 2 || !pts[len(pts)-1].At.Equal(hm(13, 52, 9)) {
		t.Fatalf("the run should end at its last reading: %+v", pts)
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].StartsCycleAfter(pts[i-1]) {
			t.Fatalf("a reset told a few minutes later broke one cycle at %s (after %s): %+v", pts[i].At, pts[i-1].At, pts)
		}
	}
	// a reset that drifted a few minutes a reading, further in all than
	// the first told: the last reading is no stand-in for the one before
	// it, which a straight line from the first would leave out
	R := hm(13, 51, 18)
	p1 := QuotaPoint{At: hm(8, 51, 19), Left: 100, ResetsAt: atPtr(R)}
	p2 := QuotaPoint{At: hm(11, 0, 0), Left: 100, ResetsAt: atPtr(R.Add(4 * time.Minute))}
	n := QuotaPoint{At: R.Add(time.Minute), Left: 100, ResetsAt: atPtr(R.Add(8 * time.Minute))}
	drift := addPoint([]QuotaPoint{p1, p2}, n)
	for i := 1; i < len(drift); i++ {
		if drift[i].StartsCycleAfter(drift[i-1]) && !drift[i].StartsCycleAfter(p2) {
			t.Fatalf("a reading of p2's cycle took p2's place and broke from p1: %+v", drift)
		}
	}
	// a window that did start again still breaks: past the reset, with
	// the next one a whole window on
	noteQuotaHistory([]SubscriptionQuota{card(hm(18, 54, 30))}, hm(13, 54, 30))
	pts = lineOf(t, QuotaHistories(day, "", ""), "a@x.com", "5 hours")
	if !pts[len(pts)-1].StartsCycleAfter(pts[len(pts)-2]) {
		t.Fatalf("the window started again at 13:54 and should break: %+v", pts)
	}
	// and a reading past the reset whose vendor still tells the reset as
	// passed is no reading of the same cycle
	a := QuotaPoint{At: hm(13, 0, 0), Left: 50, ResetsAt: atPtr(hm(13, 51, 18))}
	b := QuotaPoint{At: hm(13, 53, 0), Left: 50, ResetsAt: atPtr(hm(13, 52, 0))}
	if !newCycle(a, b) {
		t.Fatal("a reset told as already passed starts the next cycle")
	}
	// Claude's reset told at :00:00 after :59:00, read in the minute between
	c1 := QuotaPoint{At: hm(1, 0, 0), Left: 80, ResetsAt: atPtr(hm(3, 59, 0))}
	c2 := QuotaPoint{At: hm(3, 59, 30), Left: 80, ResetsAt: atPtr(hm(4, 0, 0))}
	if newCycle(c1, c2) {
		t.Fatal("Claude's reset told a minute later is the same cycle")
	}
	// a refill at a jittered reset is still a new cycle
	c3 := QuotaPoint{At: hm(3, 59, 30), Left: 100, ResetsAt: atPtr(hm(4, 0, 0))}
	if !newCycle(c1, c3) {
		t.Fatal("a window filled again is a new cycle")
	}
}

func atPtr(t time.Time) *time.Time { return &t }
