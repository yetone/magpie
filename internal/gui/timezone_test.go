package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// Settings' time zone (JackyFill on X) is saved from the page, kept by a
// save that doesn't send it, refused when it isn't a zone, and carried to
// the page by boot.js with tzshim.js, which puts the page's Date and Intl
// in it; with none set, boot.js is as before.
func TestTimeZoneSetting(t *testing.T) {
	srv := appearanceHome(t)
	boot := func() string { return lookServe(srv, "GET", "/boot.js", "").Body.String() }
	if b := boot(); strings.Contains(b, "timeZone") || strings.Contains(b, "ZDate") {
		t.Fatalf("boot.js with no zone set names one: %s", b)
	}
	if rec := lookServe(srv, "POST", "/api/settings", `{"theme":"dark","lang":"en","timeZone":"America/Los_Angeles"}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := settings.Load().TimeZone; got != "America/Los_Angeles" {
		t.Fatalf("saved zone %q", got)
	}
	b := boot()
	at := strings.Index(b, `"timeZone":"America/Los_Angeles"`)
	shim := strings.Index(b, "window.Date = ZDate")
	if at < 0 || shim < at {
		t.Fatalf("boot.js doesn't carry the zone and then the shim: %s", b)
	}
	if rec := lookServe(srv, "POST", "/api/settings", `{"theme":"light","lang":"en"}`); rec.Code != http.StatusOK || settings.Load().TimeZone != "America/Los_Angeles" {
		t.Fatalf("a save without the zone changed it: %d %q", rec.Code, settings.Load().TimeZone)
	}
	for _, bad := range []string{"Mars/Olympus", "UTC+8", "</script>", "Local"} {
		body := `{"theme":"light","lang":"en","timeZone":"` + strings.ReplaceAll(bad, `"`, `\"`) + `"}`
		if rec := lookServe(srv, "POST", "/api/settings", body); rec.Code == http.StatusOK || settings.Load().TimeZone != "America/Los_Angeles" {
			t.Fatalf("zone %q was taken: %d", bad, rec.Code)
		}
	}
	if rec := lookServe(srv, "POST", "/api/settings", `{"theme":"light","lang":"en","timeZone":""}`); rec.Code != http.StatusOK || settings.Load().TimeZone != "" {
		t.Fatalf("zone not reset: %d %q", rec.Code, settings.Load().TimeZone)
	}
	if b := boot(); strings.Contains(b, "timeZone") || strings.Contains(b, "ZDate") {
		t.Fatalf("boot.js still names a zone: %s", b)
	}
}

// Vectorpan on X keeps the computer in Los Angeles' time, the zone of a
// VPS, and wants magpie alone in China's: with the setting at
// Asia/Shanghai, the menu bar's "as of", a quota alert's reset clock and
// the day the menu bar's Today total is for are Shanghai's. The computer's
// zone is held at Los Angeles, whatever TZ the run has.
func TestTrayTimesInTheZoneSet(t *testing.T) {
	la, err1 := time.LoadLocation("America/Los_Angeles")
	sh, err2 := time.LoadLocation("Asia/Shanghai")
	if err1 != nil || err2 != nil {
		t.Skip(err1, err2)
	}
	appearanceHome(t)
	testenv.Zone(t, la)
	zone := func(name string) {
		s := settings.Load()
		s.TimeZone = name
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { zone("") })
	read := time.Date(2026, 9, 27, 1, 5, 0, 0, time.UTC)        // Sep 27 09:05 in Shanghai, Sep 26 18:05 in LA
	now := time.Date(2026, 9, 28, 15, 0, 0, 0, time.UTC)        // 23:00 in Shanghai, 08:00 in LA
	reset := time.Date(2026, 9, 28, 17, 30, 0, 0, time.UTC)     // 01:30 tomorrow in Shanghai, 10:30 today in LA
	midnight := time.Date(2026, 9, 28, 15, 59, 30, 0, time.UTC) // 30s before Shanghai's midnight
	asOf := func() string { return trayAsOf("en", provider.SubscriptionQuota{AsOf: &read}) }
	clocks := func() []string {
		return []string{provider.ResetClock(reset, now), alertClockZh(reset, now), alertClockJa(reset, now), alertClockDe(reset, now)}
	}
	summed := func() int {
		var n int
		old := trayQuerySum
		trayQuerySum = func(usage.Period) usage.Totals { n++; return usage.Totals{} }
		defer func() { trayQuerySum = old }()
		var m trayTotalMemo
		m.sum(usage.Today, midnight)
		m.sum(usage.Today, midnight.Add(40*time.Second))
		return n
	}

	zone("Asia/Shanghai")
	if settings.Location().String() != sh.String() {
		t.Fatalf("zone %v", settings.Location())
	}
	if got := asOf(); got != "\nas of Sep 27 09:05, couldn't be read just now" {
		t.Errorf("Shanghai: as of %q", got)
	}
	if got, want := clocks(), []string{"tomorrow 01:30", "明天 01:30", "明日 01:30", "morgen um 01:30"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("Shanghai: resets %q, want %q", got, want)
	}
	if n := summed(); n != 2 {
		t.Errorf("Shanghai: Today summed %d times across its midnight, want 2", n)
	}

	zone("")
	if got := asOf(); got != "\nas of Sep 26 18:05, couldn't be read just now" {
		t.Errorf("system: as of %q", got)
	}
	if got, want := clocks(), []string{"10:30", "10:30", "10:30", "um 10:30"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("system: resets %q, want %q", got, want)
	}
	if n := summed(); n != 1 {
		t.Errorf("system: Today summed %d times within LA's day, want 1", n)
	}
}

// The Usage page's Context tab reads the Routing history's day files,
// which the gateway names by the zone set (gateway.HistoryZone), so it
// asks for the days by that zone too: today's routes in the set zone's
// file were left out when the computer's day was another. The computer
// is held at UTC-11 and the zone set at UTC+14, a day apart at every
// hour; the routes go in the set zone's today and tomorrow, so the test
// can't cross a midnight between writing and reading.
func TestContextDaysInTheZoneSet(t *testing.T) {
	sandboxHome(t)
	old := served.Swap(nil)
	t.Cleanup(func() { served.Store(old) })
	behind, err1 := time.LoadLocation("Pacific/Pago_Pago")
	ahead, err2 := time.LoadLocation("Pacific/Kiritimati")
	if err1 != nil || err2 != nil {
		t.Skip(err1, err2)
	}
	testenv.Zone(t, behind)
	s := settings.Load()
	s.TimeZone = "Pacific/Kiritimati"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(ahead)
	for _, d := range []time.Time{now, now.AddDate(0, 0, 1)} {
		line := `{"id":7,"model":"m","provider":"p","done":true}` + "\n"
		if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), d.Format("2006-01-02")+".jsonl"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	recs, _ := contextRecs(httptest.NewRequest("GET", "/api/context", nil), 1)
	if len(recs) != 1 || recs[0].ID != 7 {
		t.Fatalf("today's routes in the zone set: %+v", recs)
	}
}

// usage:day, the day card's read, counts the days of the zone set
// whatever zone the page's frame names (the browser's: tzshim.js is the
// window's only), and names that zone in its answer for the page's own
// clock, the card's "issued" time (JackyFill on X: a magpie set to
// Asia/Shanghai on a computer in another zone). With none set it is the
// zone the frame named, and the answer names none. Every clock the read
// takes is held.
func TestPluginPageDayInTheZoneSet(t *testing.T) {
	on, _ := dayPlugin(t)
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Skip(err)
	}
	testenv.Zone(t, la)
	// 01:00 UTC on Dec 7: 09:00 on Dec 7 in Shanghai, 17:00 on Dec 6 in
	// Los Angeles
	call := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	held := usage.Clock
	usage.Clock = func() time.Time { return call.Add(time.Hour).In(time.Local) }
	t.Cleanup(func() { usage.Clock = held })
	usage.Append(usage.Record{Time: call, Agent: "claude", Provider: "relay", Model: "m", Input: 10, Status: 200})
	h := pageMux()
	for _, c := range []struct{ set, day, zone string }{
		{"Asia/Shanghai", "2026-12-07", "Asia/Shanghai"},
		{"", "2026-12-06", ""},
	} {
		s := settings.Load()
		s.TimeZone = c.set
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		w := pagePost(h, "/api/plugin-pages/read", map[string]any{"spec": on, "read": "usage:day", "params": map[string]any{"tz": "America/Los_Angeles"}})
		var day struct {
			Date, Today, Zone string
			Calls             int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &day) != nil {
			t.Fatalf("usage:day: %d %s", w.Code, w.Body)
		}
		if day.Date != c.day || day.Today != c.day || day.Calls != 1 || day.Zone != c.zone {
			t.Errorf("zone set %q: date %s, today %s, %d calls, zone %q; want %s, 1 call, zone %q", c.set, day.Date, day.Today, day.Calls, day.Zone, c.day, c.zone)
		}
	}
}
