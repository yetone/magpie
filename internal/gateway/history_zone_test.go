package gateway

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A magpie set to a time zone of its own (Settings › Usage › Advanced ›
// Time zone) keeps its Routing history by that zone's days: JackyFill on
// X, a magpie on a server in UTC set to Asia/Shanghai, saw a request made
// at 09:00 in Shanghai under yesterday, the server's day. The route's file,
// the live page's tallies of today, and the prune's today (which gzips the
// days that are over) are all the set zone's; with none set they are the
// computer's, as before. The computer's zone and every clock the path
// reads are held, so it is the same under any TZ.
func TestHistoryDaysInTheZoneSet(t *testing.T) {
	la, err1 := time.LoadLocation("America/Los_Angeles")
	sh, err2 := time.LoadLocation("Asia/Shanghai")
	if err1 != nil || err2 != nil {
		t.Skip(err1, err2)
	}
	setZone := func(name string) {
		t.Helper()
		s := settings.Load()
		s.TimeZone = name
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	// 01:00 UTC on Dec 7: 09:00 on Dec 7 in Shanghai, 17:00 on Dec 6 in
	// Los Angeles
	call := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	now := call.Add(time.Hour)
	historyClock = func() time.Time { return now }
	t.Cleanup(func() { historyClock = time.Now })
	route := func(id int64) Route {
		w := Weighed{ID: "p/a", Provider: "p", Name: "P", Kind: "account", Who: "a", Model: "m"}
		return Route{ID: id, Time: call, Done: true, Model: "m", Provider: "p", Order: []Weighed{w},
			Tries: []Try{{ID: w.ID, Start: call, Done: true, Millis: 100, Status: 200}}}
	}
	for _, c := range []struct {
		name     string
		computer *time.Location
		set      string
		day      string
	}{
		{"set ahead of the computer", la, "Asia/Shanghai", "2026-12-07"},
		{"set behind the computer", sh, "America/Los_Angeles", "2026-12-06"},
		{"none set: the computer's", la, "", "2026-12-06"},
		{"none set, the computer ahead", sh, "", "2026-12-07"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			// the computer's zone is held by the history's own variable:
			// swapping time.Local raced a time.Now in whatever an earlier
			// test left running (narrowWhenRead, the gateway's idle
			// release, provider's sweepStale; #4360)
			old := systemZone
			systemZone = func() *time.Location { return c.computer }
			t.Cleanup(func() { systemZone = old })
			setZone(c.set)
			saveRoute(route(1))
			pruneHistory(HistoryDir(), now)
			days, _, _ := History("")
			if len(days) != 1 || days[0].Day != c.day || days[0].Requests != 1 {
				t.Fatalf("days %+v, want the request on %s", days, c.day)
			}
			// today's file is still today's: written plain, not gzipped as
			// a day that is over
			if _, err := os.Stat(filepath.Join(HistoryDir(), c.day+".jsonl")); err != nil {
				t.Errorf("today's file: %v", err)
			}
			if _, routes, _ := History(c.day); len(routes) != 1 || routes[0].ID != 1 {
				t.Errorf("routes of %s: %+v", c.day, routes)
			}
			if got := DayTallies()[`["p","a"]`]; got.Tried != 1 || got.OK != 1 {
				t.Errorf("today's tallies: tried %d, answered %d, want 1 and 1", got.Tried, got.OK)
			}
		})
	}
}
