package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// blipDay is the day the reporter's readings are set on.
var blipDay = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

func blipAt(h, m int) time.Time {
	return blipDay.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

// breaks are the points of pts that start a cycle after the one before.
func breaks(pts []QuotaPoint) []time.Time {
	var out []time.Time
	for i := 1; i < len(pts); i++ {
		if pts[i].StartsCycleAfter(pts[i-1]) {
			out = append(out, pts[i].At)
		}
	}
	return out
}

// Norethcy on X: Devin's day went 75% → 100% → 75% left within minutes,
// its reset told the same all along, and the 100% was taken for a new
// cycle: the curve broke, and the cycle's spend was reckoned from the
// break. WorkBuddy's credits, their share unchanged, came once with no
// reset, and broke the same way. A reading the next one takes back is
// no cycle: it is left out, as it is read, and from a history that kept
// it already.
func TestQuotaHistoryOneOffReading(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reset := blipAt(20, 0)
	devin := func(left float64) SubscriptionQuota {
		r := reset
		return SubscriptionQuota{Provider: "devin", Name: "Devin", User: "d@x.com", Windows: []QuotaWindow{
			{Name: "1 day", Used: 100 - left, ResetsAt: &r, Span: 24 * time.Hour},
		}}
	}
	workbuddy := func(told bool) SubscriptionQuota {
		w := QuotaWindow{Name: "Total credits", Used: 40, Limit: 1000}
		if told {
			r := blipAt(23, 0).AddDate(0, 0, 10)
			w.ResetsAt = &r
		}
		return SubscriptionQuota{Provider: "workbuddy", Name: "WorkBuddy", User: "w@x.com", Windows: []QuotaWindow{w}}
	}
	noteQuotaHistory([]SubscriptionQuota{devin(80), workbuddy(true)}, blipAt(9, 0))
	noteQuotaHistory([]SubscriptionQuota{devin(75), workbuddy(true)}, blipAt(10, 0))
	noteQuotaHistory([]SubscriptionQuota{devin(100), workbuddy(false)}, blipAt(10, 2))
	noteQuotaHistory([]SubscriptionQuota{devin(75), workbuddy(true)}, blipAt(10, 4))
	noteQuotaHistory([]SubscriptionQuota{devin(70), workbuddy(true)}, blipAt(11, 0))

	hs := QuotaHistories(blipDay, "", "")
	for _, c := range []struct{ user, name string }{{"d@x.com", "1 day"}, {"w@x.com", "Total credits"}} {
		pts := lineOf(t, hs, c.user, c.name)
		if b := breaks(pts); len(b) > 0 {
			t.Errorf("%s: one reading taken back the next broke the cycle at %v: %+v", c.name, b, pts)
		}
		for _, p := range pts {
			if p.At.Equal(blipAt(10, 2)) {
				t.Errorf("%s: the reading taken back is kept: %+v", c.name, pts)
			}
		}
	}
	if pts := lineOf(t, hs, "d@x.com", "1 day"); pts[len(pts)-1].Left != 70 {
		t.Errorf("the readings after it go on: %+v", pts)
	}
	// left out as it was read, not only as the file is read back
	raw, err := os.ReadFile(quotaHistPath())
	if err != nil {
		t.Fatal(err)
	}
	var h quotaHist
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	for key, ws := range h {
		for name, pts := range ws {
			for _, p := range pts {
				if p.At.Equal(blipAt(10, 2)) {
					t.Errorf("%s %s: the file keeps the reading taken back: %+v", key, name, pts)
				}
			}
		}
	}
}

// A history kept before, with such a break in it, reads without it:
// from the file, from another computer's (the usage sync), and from a
// remote magpie too old to leave it out itself.
func TestQuotaHistoryOneOffReadingKeptBefore(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	reset, credits := blipAt(20, 0), blipAt(23, 0).AddDate(0, 0, 10)
	kept := func(user string) quotaHist {
		return quotaHist{
			"devin|" + user: {"1 day": {
				{At: blipAt(10, 0), Left: 75, ResetsAt: &reset},
				{At: blipAt(10, 2), Left: 100, ResetsAt: &reset},
				{At: blipAt(10, 4), Left: 75, ResetsAt: &reset},
			}},
			"workbuddy|" + user: {"Total credits": {
				{At: blipAt(10, 0), Left: 60, ResetsAt: &credits},
				{At: blipAt(10, 2), Left: 60, Limit: 1000},
				{At: blipAt(10, 4), Left: 60, ResetsAt: &credits},
			}},
		}
	}
	check := func(how string, hs []QuotaHistory, user string) {
		t.Helper()
		for _, h := range hs {
			if h.User != user {
				continue
			}
			for _, l := range h.Lines {
				if b := breaks(l.Points); len(b) > 0 || len(l.Points) != 2 {
					t.Errorf("%s: %s/%s still breaks at %v: %+v", how, h.Provider, l.Name, b, l.Points)
				}
			}
		}
	}
	b, _ := json.Marshal(kept("file@x.com"))
	path := quotaHistPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	check("the file", QuotaHistories(blipDay, "", ""), "file@x.com")

	b, _ = json.Marshal(kept("synced@x.com"))
	if err := MergeQuotaHistory(b, blipAt(12, 0)); err != nil {
		t.Fatal(err)
	}
	check("another computer's", QuotaHistories(blipDay, "", ""), "synced@x.com")
	// and the file written since keeps it out too, as it is on disk
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var h quotaHist
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"file@x.com", "synced@x.com"} {
		if n := len(h["devin|"+user]["1 day"]); n != 2 {
			t.Errorf("the file written since keeps %d points of %s's, not 2: %+v", n, user, h["devin|"+user])
		}
	}

	var remote []QuotaHistory
	for k, ws := range kept("remote@x.com") {
		p, u, _ := strings.Cut(k, "|")
		r := QuotaHistory{Provider: p, User: u}
		for name, pts := range ws {
			r.Lines = append(r.Lines, QuotaLine{Name: name, Points: pts})
		}
		remote = append(remote, r)
	}
	remoteQuotaHome(t, &fakePeer{hist: remote})
	check("a remote magpie's", RemoteQuotaHistories(context.Background(), "7"), "remote@x.com")
}

// What still starts a cycle: a refill that stays, a reset moved on, and
// a reset no longer told that stays untold.
func TestQuotaHistoryOneOffReadingRealResets(t *testing.T) {
	R := blipAt(20, 0)
	p := func(m int, left float64, reset *time.Time) QuotaPoint {
		return QuotaPoint{At: blipAt(10, m), Left: left, ResetsAt: reset}
	}
	next := R.Add(24 * time.Hour)
	for name, pts := range map[string][]QuotaPoint{
		"a refill that stays, its reset the same": {p(0, 75, &R), p(2, 100, &R), p(4, 99, &R), p(6, 98, &R)},
		"a reset moved a day on":                  {p(0, 75, &R), p(2, 100, &next), p(4, 75, &next)},
		"a reset no longer told":                  {p(0, 75, &R), p(2, 75, nil), p(4, 75, nil)},
		"a reset told again a day on":             {p(0, 75, &R), p(2, 75, nil), p(4, 100, &next)},
	} {
		var got []QuotaPoint
		for _, n := range pts {
			got = addPoint(got, n)
		}
		if len(breaks(got)) == 0 {
			t.Errorf("%s: no new cycle: %+v", name, got)
		}
		if len(breaks(withoutBlips(pts))) == 0 {
			t.Errorf("%s, read from a kept history: no new cycle", name)
		}
	}
	// a pool with no reset topped up by a grant and spent from goes up
	// and down so (raccoon's Daily pool, TestWithWindowHoldsReckonsAPool-
	// AcrossItsGrants), and a reset told elsewhere for one reading is a
	// stale replica's, judged by vendor (TestQuotaStaleKeptBefore)
	for name, pts := range map[string][]QuotaPoint{
		"a grant, then spent":     {{At: blipAt(10, 0), Left: 83.33, Limit: 4200}, {At: blipAt(10, 2), Left: 90.48, Limit: 4200}, {At: blipAt(10, 4), Left: 85.71, Limit: 4200}},
		"a reset told a day back": {p(0, 75, &next), p(2, 75, &R), p(4, 74, &next)},
	} {
		if got := withoutBlips(pts); len(got) != 3 {
			t.Errorf("%s: left out: %+v", name, got)
		}
	}
}
