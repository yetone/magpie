package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// agyCard is an agy-cli reading as the plugin gives it: a model family's
// window at its pool's bucket, and the pool's own 7-day window.
func agyCard(provider string, left float64, reset time.Time) SubscriptionQuota {
	week := 7 * 24 * time.Hour
	r := reset
	return SubscriptionQuota{Provider: provider, Name: "agy CLI", User: "a@x.com", Windows: []QuotaWindow{
		{Name: "Gemini 3.8 Flash", Model: "gemini-3.8-flash", Family: "Gemini", Pool: "Gemini", Aside: true, Used: 100 - left, Span: week, ResetsAt: &r},
		{Name: "7 days", Pool: "Gemini", Aside: true, Used: 100 - left, Span: week, ResetsAt: &r},
	}}
}

// TestQuotaStaleReplicaAfterReset: Google's quota, after a reset, answers
// from replicas that still tell the window the reset ended. The owner's
// agy readings of 11-17 (Gemini 7 days, to the second): 7.32% left of the
// window to 11-21 00:00:17, then the reset at 23:28:31, then the old
// window again at 23:30:55 and 23:37:11 between readings of the new one.
// The old window's readings aren't kept, and the card shows the new
// window: its share, its reset, and so its start and pace.
func TestQuotaStaleReplicaAfterReset(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	oldReset := mustTime(t, "2026-11-21T00:00:17Z")
	readings := []struct {
		at    string
		left  float64
		reset string
	}{
		{"2026-11-17T09:44:06Z", 7.32, "2026-11-21T00:00:17Z"},
		{"2026-11-17T23:28:31Z", 100, "2026-11-24T23:28:31Z"},
		{"2026-11-17T23:29:41Z", 100, "2026-11-24T23:29:40Z"},
		{"2026-11-17T23:30:55Z", 5.05, "2026-11-21T00:00:17Z"},
		{"2026-11-17T23:34:31Z", 100, "2026-11-24T23:34:31Z"},
		{"2026-11-17T23:37:11Z", 5.05, "2026-11-21T00:00:17Z"},
	}
	var last []SubscriptionQuota
	for _, r := range readings {
		at := mustTime(t, r.at)
		last = []SubscriptionQuota{agyCard("agy-cli", r.left, mustTime(t, r.reset))}
		last[0].ReadAt = &at
		noteQuotaHistory(last, at)
	}

	pts := lineOf(t, QuotaHistories(mustTime(t, "2026-11-17T00:00:00Z"), "", ""), "a@x.com", "Gemini · 7 days")
	for _, p := range pts[1:] {
		if p.ResetsAt.Equal(oldReset) {
			t.Errorf("a stale replica's reading of the ended window was kept: %+v", pts)
		}
	}
	if got := pts[len(pts)-1]; got.Left != 100 || got.Start.Before(mustTime(t, "2026-11-17T23:28:31Z")) {
		t.Errorf("last point = %+v, want the new window's", got)
	}

	// the card read last (a stale replica's) shows the new window
	readAt := mustTime(t, "2026-11-17T23:37:11Z")
	for _, w := range last[0].Windows {
		if w.Used != 0 || w.ResetsAt == nil || w.ResetsAt.Equal(oldReset) {
			t.Errorf("%s: used %v, reset %v; want the new window's 0 and its reset", w.Name, w.Used, w.ResetsAt)
			continue
		}
		start, _, ok := w.Bounds(readAt)
		if !ok || start.Before(mustTime(t, "2026-11-17T23:28:31Z")) {
			t.Errorf("%s starts %v, want at or after the reset", w.Name, start)
		}
	}
}

// TestQuotaStaleKeptBefore: flips recorded before stale replicas were
// known (the owner's of 11-21, Gemini 7 days) are left out of what the
// Usage page reads, so the cycle starts where the reset began it.
func TestQuotaStaleKeptBefore(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	type pt struct{ at, start, reset string }
	old := pt{"", "2026-11-20T15:24:43Z", "2026-11-27T15:24:43Z"}
	cur := pt{"", "2026-11-21T08:48:20Z", "2026-11-28T08:48:20Z"}
	var pts []QuotaPoint
	for _, r := range []struct {
		at   string
		left float64
		w    pt
	}{
		{"2026-11-21T08:44:36Z", 99.67, old},
		{"2026-11-21T08:48:31Z", 98.41, old},
		{"2026-11-21T08:49:51Z", 99.91, cur},
		{"2026-11-21T08:53:37Z", 98.85, cur},
		{"2026-11-21T08:56:07Z", 98.33, old},
		{"2026-11-21T08:57:22Z", 98.79, cur},
		{"2026-11-21T09:00:36Z", 98.31, old},
		{"2026-11-21T09:02:50Z", 98.76, cur},
	} {
		s, e := mustTime(t, r.w.start), mustTime(t, r.w.reset)
		pts = append(pts, QuotaPoint{At: mustTime(t, r.at), Left: r.left, Start: &s, ResetsAt: &e})
	}
	h := quotaHist{"agy-cli|a@x.com": {"Gemini · 7 days": pts}, "codex|a@x.com": {"Weekly": pts}}
	b, _ := json.Marshal(h)
	if err := os.MkdirAll(filepath.Dir(quotaHistPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(quotaHistPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	hs := QuotaHistories(mustTime(t, "2026-11-21T00:00:00Z"), "", "")
	var got []QuotaPoint
	for _, a := range hs {
		if a.Provider == "agy-cli" {
			got = a.Lines[0].Points
		}
		if a.Provider == "codex" && len(a.Lines[0].Points) != len(pts) {
			t.Errorf("another vendor's window moving back was changed: %d points of %d", len(a.Lines[0].Points), len(pts))
		}
	}
	if len(got) != 6 {
		t.Fatalf("got %d points, want the old window's two before the reset and the new window's four: %+v", len(got), got)
	}
	for _, p := range got[2:] {
		if !p.Start.Equal(mustTime(t, cur.start)) {
			t.Errorf("after the reset, a reading of the old window: %+v", p)
		}
	}
}

// TestQuotaStaleOnlyGoogle: another vendor's reading of an earlier window
// is taken as it says, and agy's first use after an unused stretch (its
// reset rolling with each reading, then fixed) is not a stale one.
func TestQuotaStaleOnlyGoogle(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t0 := mustTime(t, "2026-11-17T23:00:00Z")
	note := func(provider string, m int, left float64, reset time.Time) SubscriptionQuota {
		at := t0.Add(time.Duration(m) * time.Minute)
		qs := []SubscriptionQuota{agyCard(provider, left, reset)}
		qs[0].ReadAt = &at
		noteQuotaHistory(qs, at)
		return qs[0]
	}
	note("codex", 0, 100, t0.Add(7*24*time.Hour))
	if q := note("codex", 10, 5, t0.Add(3*24*time.Hour)); q.Windows[1].Used != 95 {
		t.Errorf("codex's reading was changed: %+v", q.Windows[1])
	}
	// unused: the reset rolls; first used at 30, read at 40
	note("agy-cli", 0, 100, t0.Add(7*24*time.Hour))
	note("agy-cli", 20, 100, t0.Add(20*time.Minute+7*24*time.Hour))
	if q := note("agy-cli", 40, 98, t0.Add(30*time.Minute+7*24*time.Hour)); q.Windows[1].Used != 2 {
		t.Errorf("first use after a rolling reset taken for stale: %+v", q.Windows[1])
	}
}

// TestAgyCardHasQuotaHistory: agy-cli's card, read by magpie every ten
// minutes for the account agy is on, is noted like every card: its curve
// is kept, and a stale replica's reading of the window a reset ended shows
// the later window. Since agy's usage was read only when asked its cards
// were left out, so the Usage page's curve under agy's card was gone and
// the card showed whichever replica answered last (tmr11235 on X).
func TestAgyCardHasQuotaHistory(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	card := PluginID(agyCLIID)
	if !isAgyCard(SubscriptionQuota{Provider: card}) {
		t.Fatalf("%s isn't agy's card", card)
	}
	oldReset := mustTime(t, "2026-11-21T00:00:17Z")
	readings := []struct {
		at    string
		left  float64
		reset string
	}{
		{"2026-11-17T09:44:06Z", 7.32, "2026-11-21T00:00:17Z"},
		{"2026-11-17T23:28:31Z", 100, "2026-11-24T23:28:31Z"},
		{"2026-11-17T23:30:55Z", 5.05, "2026-11-21T00:00:17Z"},
	}
	var last []SubscriptionQuota
	for _, r := range readings {
		at := mustTime(t, r.at)
		last = []SubscriptionQuota{agyCard(card, r.left, mustTime(t, r.reset))}
		last[0].ReadAt = &at
		noteCardHistory(last, at)
	}
	pts := lineOf(t, QuotaHistories(mustTime(t, "2026-11-17T00:00:00Z"), "", ""), "a@x.com", "Gemini · 7 days")
	if len(pts) != 2 {
		t.Fatalf("agy-cli's card history = %+v, want its two readings of the current windows", pts)
	}
	for _, w := range last[0].Windows {
		if w.Used != 0 || w.ResetsAt == nil || w.ResetsAt.Equal(oldReset) {
			t.Errorf("%s: used %v, reset %v; want the new window's 0, not the stale replica's", w.Name, w.Used, w.ResetsAt)
		}
	}
}

// TestQuotaStaleLaterWindowNotToldAgain: tmr11235 on X (Google AI Ultra,
// agy-cli). The Usage page's card held Gemini's 7 days at 8.4% used, to
// 12-09 14:54, and its curve at 92% left, while the account row, the
// reading itself, said 40.5%. A reading of 12-02 told a window from 12-02
// 14:54; every reading since told an earlier one, so each was taken for a
// stale replica's, left out of the history, and shown as 12-02's window,
// with no end till 12-09. A later window no reading has told for days is
// not the current one: the card shows what was read, and its curve goes
// on. The 5 hours' 0.9%, which the card and the row agreed on, is as read.
// The reading's own 7-day reset isn't in the screenshots (the row shows
// none); 12-08 09:30 stands for any reset before 12-09 14:54.
func TestQuotaStaleLaterWindowNotToldAgain(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	week, five := 7*24*time.Hour, 5*time.Hour
	card := func(at time.Time, used5 float64, reset5 time.Time, used7 float64, reset7 time.Time) []SubscriptionQuota {
		r5, r7 := reset5, reset7
		q := SubscriptionQuota{Provider: PluginID(agyCLIID), Name: "agy CLI", User: "a@x.com", ReadAt: &at, Windows: []QuotaWindow{
			{Name: "Gemini 3.8 Flash", Model: "gemini-3.8-flash", Family: "Gemini", Pool: "Gemini", Aside: true, Used: used7, Span: week, ResetsAt: &r7},
			{Name: "5 hours", Pool: "Gemini", Aside: true, Used: used5, Span: five, ResetsAt: &r5},
			{Name: "7 days", Pool: "Gemini", Aside: true, Used: used7, Span: week, ResetsAt: &r7},
		}}
		return []SubscriptionQuota{q}
	}
	later := mustTime(t, "2026-12-09T14:54:00+08:00")
	at := mustTime(t, "2026-12-02T16:00:00+08:00")
	noteCardHistory(card(at, 2, mustTime(t, "2026-12-02T20:30:00+08:00"), 8.4, later), at)

	reset7 := mustTime(t, "2026-12-08T09:30:00+08:00")
	reset5 := mustTime(t, "2026-12-05T12:06:00+08:00")
	var last []SubscriptionQuota
	for m := 0; m <= 60; m += 10 {
		at := mustTime(t, "2026-12-05T10:00:00+08:00").Add(time.Duration(m) * time.Minute)
		last = card(at, 0.9, reset5, 40.5, reset7)
		noteCardHistory(last, at)
	}
	for _, w := range last[0].Windows {
		want, reset := 40.5, reset7
		if w.Name == "5 hours" {
			want, reset = 0.9, reset5
		}
		if w.Used != want || w.ResetsAt == nil || !w.ResetsAt.Equal(reset) {
			t.Errorf("%s: used %v, reset %v; want the reading's %v to %v", w.Name, w.Used, w.ResetsAt, want, reset)
		}
	}
	pts := lineOf(t, QuotaHistories(mustTime(t, "2026-12-01T00:00:00+08:00"), "", ""), "a@x.com", "Gemini · 7 days")
	if got := pts[len(pts)-1]; got.Left != 59.5 || !got.ResetsAt.Equal(reset7) {
		t.Errorf("the curve's last point = %+v, want the reading's 59.5%% left to %v", got, reset7)
	}
}
