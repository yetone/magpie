package access

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

func TestLimitWindow(t *testing.T) {
	loc := time.FixedZone("X", 8*3600)
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ period, now, start, reset string }{
		{"day", "2026-10-03 23:59", "2026-10-03 00:00", "2026-10-04 00:00"},
		{"day", "2026-12-31 00:00", "2026-12-31 00:00", "2027-01-01 00:00"},
		{"week", "2026-10-03 12:00", "2026-09-28 00:00", "2026-10-05 00:00"}, // a Saturday: from Monday
		{"week", "2026-10-04 23:00", "2026-09-28 00:00", "2026-10-05 00:00"}, // Sunday is the week's last day
		{"week", "2026-10-05 00:00", "2026-10-05 00:00", "2026-10-12 00:00"},
		{"month", "2026-10-31 18:00", "2026-10-01 00:00", "2026-11-01 00:00"},
		{"month", "2026-12-15 08:00", "2026-12-01 00:00", "2027-01-01 00:00"},
	} {
		start, reset := Window(c.period, at(c.now))
		if !start.Equal(at(c.start)) || !reset.Equal(at(c.reset)) {
			t.Errorf("%s at %s: %s – %s", c.period, c.now, start, reset)
		}
	}
}

func TestLimitValid(t *testing.T) {
	if l, err := (&Limit{Period: "day"}).Valid(); l != nil || err != nil {
		t.Fatal("no cap is no limit", l, err)
	}
	if l, err := (*Limit)(nil).Valid(); l != nil || err != nil {
		t.Fatal(l, err)
	}
	if l, err := (&Limit{Tokens: 5}).Valid(); err != nil || l.Period != "day" {
		t.Fatal("a period is a day unless said", l, err)
	}
	if l, err := (&Limit{Period: "week", Days: 9, Tokens: 5}).Valid(); err != nil || l.Days != 0 {
		t.Fatal("a calendar period has no days", l, err)
	}
	if l, err := (&Limit{Period: "days", Days: 10, Cost: 800}).Valid(); err != nil || l.Days != 10 {
		t.Fatal(l, err)
	}
	for _, bad := range []Limit{{Period: "hour", Tokens: 1}, {Period: "day", Tokens: -1}, {Period: "day", Cost: -2},
		{Period: "days", Tokens: 1}, {Period: "days", Days: -3, Tokens: 1}, {Period: "days", Days: MaxDays + 1, Tokens: 1}} {
		if _, err := bad.Valid(); err == nil {
			t.Error("accepted", bad)
		}
	}
}

// An N-day cycle (#1509) runs from when the limit was set, each next one
// N×24h of absolute time after the last: the same instants whatever the
// time zone the clock is read in, and a summer-time change doesn't move
// them.
func TestLimitDaysCycle(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no tz database:", err)
	}
	// set at 15:30 two days before New York's clocks went back (2026-11-01)
	since := time.Date(2026, 10, 30, 15, 30, 0, 0, ny)
	day := 24 * time.Hour
	l := &Limit{Period: "days", Days: 10, Cost: 800, Since: since}
	for _, c := range []struct {
		now         time.Time
		start, rest time.Duration // from since
	}{
		{since, 0, 10 * day},
		{since.Add(10*day - time.Nanosecond), 0, 10 * day},
		{since.Add(10 * day), 10 * day, 20 * day},
		{since.Add(57*day + 3*time.Hour), 50 * day, 60 * day},
	} {
		for _, loc := range []*time.Location{ny, time.UTC, time.FixedZone("UTC+8", 8*3600)} {
			start, reset := l.Window(c.now.In(loc))
			if !start.Equal(since.Add(c.start)) || !reset.Equal(since.Add(c.rest)) {
				t.Errorf("at %s: %s – %s, want %s – %s", c.now.In(loc), start, reset, since.Add(c.start), since.Add(c.rest))
			}
			if start.Location() != loc {
				t.Errorf("the window is said in %s, not the clock's %s", start.Location(), loc)
			}
		}
	}
	// across the change the day is 24 hours, so the wall clock moves
	one := &Limit{Period: "days", Days: 1, Tokens: 5, Since: since}
	start, reset := one.Window(since.Add(2*day + time.Hour))
	if reset.Sub(start) != day || reset.Hour() != 14 || reset.Minute() != 30 {
		t.Errorf("across summer time: %s – %s", start, reset)
	}
	// the clock set back before it was set: the first cycle
	if start, reset := l.Window(since.Add(-time.Hour)); !start.Equal(since) || !reset.Equal(since.Add(10*day)) {
		t.Errorf("before since: %s – %s", start, reset)
	}
	// written by hand without a since: from the Unix epoch, the same on every read
	hand := &Limit{Period: "days", Days: 7, Tokens: 5}
	a, _ := hand.Window(since)
	b, _ := hand.Window(since.Add(time.Hour))
	if !a.Equal(b) || a.Sub(time.Unix(0, 0))%(7*day) != 0 {
		t.Errorf("hand-written cycle: %s, %s", a, b)
	}
}

// A calendar limit reset (#1509) counts from the reset to the window's
// own end; a reset in an earlier window doesn't move the next one.
func TestLimitCalendarReset(t *testing.T) {
	loc := time.FixedZone("X", 8*3600)
	now := time.Date(2026, 10, 7, 18, 0, 0, 0, loc) // a Wednesday
	reset := time.Date(2026, 10, 7, 9, 15, 0, 0, loc)
	l := &Limit{Period: "week", Tokens: 5, Since: reset}
	start, end := l.Window(now)
	if !start.Equal(reset) || !end.Equal(time.Date(2026, 10, 12, 0, 0, 0, 0, loc)) {
		t.Fatalf("reset this week: %s – %s", start, end)
	}
	start, end = l.Window(now.AddDate(0, 0, 7))
	if !start.Equal(time.Date(2026, 10, 12, 0, 0, 0, 0, loc)) || !end.Equal(time.Date(2026, 10, 19, 0, 0, 0, 0, loc)) {
		t.Fatalf("the week after: %s – %s", start, end)
	}
	// never reset: the calendar's
	l.Since = time.Time{}
	if start, _ := l.Window(now); !start.Equal(time.Date(2026, 10, 5, 0, 0, 0, 0, loc)) {
		t.Fatal(start)
	}
}

// Setting a limit: an N-day cycle starts when it is set and keeps its
// start while only its caps change; a new period or cycle starts over; a
// since the caller sends is never kept; a key from before #1509 keeps its
// calendar window untouched; Reset counts from now, tokens and cost both.
func TestLimitSetAndReset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clock := time.Date(2026, 10, 10, 8, 0, 0, 0, time.UTC)
	Now = func() time.Time { return clock }
	t.Cleanup(func() { Now = time.Now })
	// a key as an older magpie kept it
	old := `[{"id":"k1","name":"Old","secret":"sk-magpie-key-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","limit":{"period":"week","tokens":5000}}]`
	if err := os.MkdirAll(strings.TrimSuffix(Path(), "caller-keys.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	limitOf := func() *Limit {
		t.Helper()
		keys, err := List()
		if err != nil || len(keys) != 1 {
			t.Fatal(keys, err)
		}
		return keys[0].Limit
	}
	set := func(l *Limit) {
		t.Helper()
		if _, err := Update("limit-key", Change{Key: "k1", Limit: l}); err != nil {
			t.Fatal(err)
		}
	}
	if l := limitOf(); l.Period != "week" || l.Tokens != 5000 || !l.Since.IsZero() {
		t.Fatalf("an old limit read as %+v", l)
	}
	// renamed: the limit is as it was, byte for byte
	if _, err := Update("rename-key", Change{Key: "k1", Name: "Older"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(Path()); strings.Contains(string(b), "since") || strings.Contains(string(b), "days") {
		t.Fatalf("a rename wrote %s", b)
	}
	set(&Limit{Period: "week", Tokens: 6000})
	if l := limitOf(); !l.Since.IsZero() {
		t.Fatalf("a calendar limit's new cap gave it a since: %+v", l)
	}
	set(&Limit{Period: "days", Days: 10, Cost: 800, Since: clock.Add(-99 * time.Hour)})
	if l := limitOf(); l.Period != "days" || l.Days != 10 || !l.Since.Equal(clock) {
		t.Fatalf("a 10-day cycle set at %s: %+v", clock, l)
	}
	set1 := clock
	clock = clock.Add(50 * time.Hour)
	set(&Limit{Period: "days", Days: 10, Cost: 900, Tokens: 1000})
	if l := limitOf(); !l.Since.Equal(set1) || l.Cost != 900 {
		t.Fatalf("a new cap restarted the cycle: %+v", l)
	}
	set(&Limit{Period: "days", Days: 7, Cost: 900})
	if l := limitOf(); !l.Since.Equal(clock) {
		t.Fatalf("a new cycle length kept the old start: %+v", l)
	}
	clock = clock.Add(time.Hour)
	if _, err := Update("reset-limit-key", Change{Key: "k1"}); err != nil {
		t.Fatal(err)
	}
	if l := limitOf(); !l.Since.Equal(clock) || l.Days != 7 || l.Cost != 900 {
		t.Fatalf("reset: %+v", l)
	}
	// the store reloads as a restart would
	if who, ok := Authenticate("sk-magpie-key-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); !ok || !who.Limit.Since.Equal(clock) {
		t.Fatalf("after a reload: %+v", who.Limit)
	}
	set(&Limit{Period: "month", Tokens: 10})
	if l := limitOf(); !l.Since.IsZero() || l.Days != 0 {
		t.Fatalf("back to a calendar month: %+v", l)
	}
	clock = clock.Add(time.Hour)
	if _, err := Update("reset-limit-key", Change{Key: "k1"}); err != nil {
		t.Fatal(err)
	}
	if l := limitOf(); !l.Since.Equal(clock) || l.Period != "month" {
		t.Fatalf("a calendar reset: %+v", l)
	}
	set(nil)
	if _, err := Update("reset-limit-key", Change{Key: "k1"}); err == nil {
		t.Fatal("reset a key with no limit")
	}
	if _, err := Update("reset-limit-key", Change{Key: "nope"}); err == nil {
		t.Fatal("reset a missing key")
	}
}

// An "hours" limit (#2102) runs cycles of N hours from when it was set,
// in absolute time like a "days" one: a 5-hour key turns over every 5
// hours whatever the clock or zone says.
func TestLimitHoursCycle(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no tz database:", err)
	}
	// set at 23:10 the night New York's clocks went back (2026-11-01 02:00)
	since := time.Date(2026, 10, 31, 23, 10, 0, 0, ny)
	h := time.Hour
	l := &Limit{Period: "hours", Hours: 5, Tokens: 200_000, Since: since}
	for _, c := range []struct {
		now         time.Time
		start, rest time.Duration // from since
	}{
		{since, 0, 5 * h},
		{since.Add(5*h - time.Nanosecond), 0, 5 * h},
		{since.Add(5 * h), 5 * h, 10 * h},
		{since.Add(23*h + 59*time.Minute), 20 * h, 25 * h},
		{since.Add(24 * 7 * h), 165 * h, 170 * h},
	} {
		for _, loc := range []*time.Location{ny, time.UTC, time.FixedZone("UTC+8", 8*3600)} {
			start, reset := l.Window(c.now.In(loc))
			if !start.Equal(since.Add(c.start)) || !reset.Equal(since.Add(c.rest)) {
				t.Errorf("at %s: %s – %s, want %s – %s", c.now.In(loc), start, reset, since.Add(c.start), since.Add(c.rest))
			}
		}
	}
	if got := l.Per(); got != "5-hour cycle" {
		t.Errorf("Per: %q", got)
	}
	for _, c := range []struct {
		in Limit
		ok bool
	}{
		{Limit{Period: "hours", Hours: 5, Tokens: 1}, true},
		{Limit{Period: "hours", Hours: 1, Tokens: 1}, true},
		{Limit{Period: "hours", Hours: MaxHours, Tokens: 1}, true},
		{Limit{Period: "hours", Hours: 0, Tokens: 1}, false},
		{Limit{Period: "hours", Hours: MaxHours + 1, Tokens: 1}, false},
		{Limit{Period: "hours", Hours: -5, Tokens: 1}, false},
	} {
		v, err := c.in.Valid()
		if (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.in, err)
		}
		if err == nil && (v.Hours != c.in.Hours || v.Days != 0) {
			t.Errorf("%+v kept as %+v", c.in, v)
		}
	}
	// a stray Hours on another period isn't kept
	if v, _ := (&Limit{Period: "days", Days: 2, Hours: 5, Tokens: 1}).Valid(); v.Hours != 0 {
		t.Errorf("days kept hours: %+v", v)
	}
	if v, _ := (&Limit{Period: "day", Hours: 5, Tokens: 1}).Valid(); v.Hours != 0 {
		t.Errorf("day kept hours: %+v", v)
	}
}

// Setting an "hours" limit starts its cycle; a new cap keeps it, a new N
// or a switch from N days to N hours starts a new one, and Reset usage
// starts one from then (#2102).
func TestLimitHoursSetAndReset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clock := time.Date(2026, 10, 10, 8, 0, 0, 0, time.UTC)
	Now = func() time.Time { return clock }
	t.Cleanup(func() { Now = time.Now })
	k := Key{ID: "k2"}
	keys := `[{"id":"k2","name":"Family","secret":"sk-magpie-key-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]`
	if err := os.MkdirAll(strings.TrimSuffix(Path(), "caller-keys.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(keys), 0o600); err != nil {
		t.Fatal(err)
	}
	limitOf := func() *Limit {
		t.Helper()
		keys, err := List()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range keys {
			if x.ID == k.ID {
				return x.Limit
			}
		}
		t.Fatal("no key")
		return nil
	}
	set := func(l *Limit) {
		t.Helper()
		if _, err := Update("limit-key", Change{Key: k.ID, Limit: l}); err != nil {
			t.Fatal(err)
		}
	}
	set(&Limit{Period: "days", Days: 5, Tokens: 1000})
	clock = clock.Add(time.Hour)
	set(&Limit{Period: "hours", Hours: 5, Tokens: 1000})
	if l := limitOf(); l.Period != "hours" || l.Hours != 5 || l.Days != 0 || !l.Since.Equal(clock) {
		t.Fatalf("5 days to 5 hours: %+v", l)
	}
	set1 := clock
	clock = clock.Add(3 * time.Hour)
	set(&Limit{Period: "hours", Hours: 5, Tokens: 2000})
	if l := limitOf(); !l.Since.Equal(set1) {
		t.Fatalf("a new cap restarted the cycle: %+v", l)
	}
	set(&Limit{Period: "hours", Hours: 6, Tokens: 2000})
	if l := limitOf(); !l.Since.Equal(clock) {
		t.Fatalf("a new N kept the old start: %+v", l)
	}
	clock = clock.Add(2 * time.Hour)
	if _, err := Update("reset-limit-key", Change{Key: k.ID}); err != nil {
		t.Fatal(err)
	}
	l := limitOf()
	if !l.Since.Equal(clock) || l.Hours != 6 {
		t.Fatalf("reset: %+v", l)
	}
	if start, reset := l.Window(clock.Add(time.Minute)); !start.Equal(clock) || !reset.Equal(clock.Add(6*time.Hour)) {
		t.Fatalf("after reset: %s – %s", start, reset)
	}
}

// A key holds several limits at once (#2227): the first stays where an
// older magpie reads it, the rest go beside it, and each is added,
// changed, removed and reset on its own.
func TestSeveralLimits(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clock := time.Date(2026, 10, 10, 8, 0, 0, 0, time.UTC)
	Now = func() time.Time { return clock }
	t.Cleanup(func() { Now = time.Now })
	secret, err := Update("add-key", Change{Name: "Shared"})
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := List()
	id := keys[0].ID
	at := func(n int, l *Limit) error {
		_, err := Update("limit-key", Change{Key: id, Limit: l, Index: &n})
		return err
	}
	limits := func() []*Limit {
		t.Helper()
		keys, err := List()
		if err != nil || len(keys) != 1 {
			t.Fatal(keys, err)
		}
		return keys[0].Limits()
	}
	if err := at(0, &Limit{Period: "hours", Hours: 5, Cost: 10}); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Hour)
	if err := at(1, &Limit{Period: "week", Cost: 50}); err != nil {
		t.Fatal(err)
	}
	if err := at(2, &Limit{Period: "days", Days: 30, Tokens: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	ls := limits()
	if len(ls) != 3 || ls[0].Hours != 5 || ls[1].Period != "week" || ls[2].Days != 30 || !ls[2].Since.Equal(clock) {
		t.Fatalf("three limits kept as %+v %+v %+v", ls[0], ls[1], ls[2])
	}
	// the first is where an older magpie reads a key's limit
	b, _ := os.ReadFile(Path())
	var saved []map[string]json.RawMessage
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved[0]["limit"]), `"hours": 5`) || !strings.Contains(string(saved[0]["moreLimits"]), `"week"`) {
		t.Fatalf("saved as %s", b)
	}
	if err := at(3, &Limit{Period: "week", Tokens: 5}); err == nil || !strings.Contains(err.Error(), "already has a limit") {
		t.Fatalf("a second week limit: %v", err)
	}
	if err := at(5, &Limit{Period: "day", Tokens: 5}); err == nil {
		t.Fatal("a limit past the end was added")
	}
	if err := at(3, &Limit{Period: "day", Tokens: 5}); err != nil {
		t.Fatal(err)
	}
	if err := at(4, &Limit{Period: "month", Tokens: 5}); err != nil {
		t.Fatal(err)
	}
	if err := at(5, &Limit{Period: "hours", Hours: 1, Tokens: 5}); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("a sixth limit: %v", err)
	}
	// changing one keeps its cycle and leaves the others alone
	clock = clock.Add(time.Hour)
	if err := at(2, &Limit{Period: "days", Days: 30, Tokens: 2_000_000}); err != nil {
		t.Fatal(err)
	}
	if ls := limits(); len(ls) != 5 || ls[2].Tokens != 2_000_000 || !ls[2].Since.Equal(clock.Add(-time.Hour)) || ls[0].Cost != 10 {
		t.Fatalf("after a change: %+v", ls[2])
	}
	// one reset, then all
	if _, err := Update("reset-limit-key", Change{Key: id, Index: new(1)}); err != nil {
		t.Fatal(err)
	}
	if ls := limits(); !ls[1].Since.Equal(clock) || ls[0].Since.Equal(clock) {
		t.Fatalf("reset one: %+v %+v", ls[0], ls[1])
	}
	clock = clock.Add(time.Hour)
	if _, err := Update("reset-limit-key", Change{Key: id}); err != nil {
		t.Fatal(err)
	}
	for i, l := range limits() {
		if !l.Since.Equal(clock) {
			t.Fatalf("reset all left limit %d at %s", i, l.Since)
		}
	}
	// removing the first moves the next into its place
	for range 4 {
		if err := at(0, nil); err != nil {
			t.Fatal(err)
		}
	}
	keys, _ = List()
	if l := keys[0].Limit; l == nil || l.Period != "month" || keys[0].More != nil {
		t.Fatalf("after removing four: %+v %+v", l, keys[0].More)
	}
	// the single-limit form makes one the only limit again
	at(1, &Limit{Period: "day", Tokens: 9})
	if _, err := Update("limit-key", Change{Key: id, Limit: &Limit{Period: "week", Tokens: 7}}); err != nil {
		t.Fatal(err)
	}
	if ls := limits(); len(ls) != 1 || ls[0].Period != "week" {
		t.Fatalf("the single form left %d limits", len(ls))
	}
	who, ok := Authenticate(secret)
	if !ok || len(who.Limits()) != 1 {
		t.Fatalf("authenticated with %+v", who)
	}
	at(1, &Limit{Period: "day", Tokens: 9})
	if who, _ := Authenticate(secret); len(who.Limits()) != 2 || who.More[0].Period != "day" {
		t.Fatalf("authenticated without its second limit: %+v", who.More)
	}
}

// A "total" limit (@Cyrus_4433 on X) is a kept period: it starts when set
// or reset, ends a century off, and an old file without it reads the same.
func TestLimitTotal(t *testing.T) {
	since := time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC)
	l := &Limit{Period: "total", Cost: 300, Since: since}
	for _, now := range []time.Time{since, since.AddDate(0, 7, 0), since.AddDate(40, 0, 0)} {
		start, reset := l.Window(now)
		if !start.Equal(since) || !reset.After(now.AddDate(50, 0, 0)) {
			t.Errorf("at %s: %s – %s", now, start, reset)
		}
	}
	if start, _ := (&Limit{Period: "total", Cost: 1}).Window(since); !start.Equal(epoch) {
		t.Errorf("no Since starts at %s", start)
	}
	v, err := (&Limit{Period: "total", Days: 3, Hours: 4, Cost: 300}).Valid()
	if err != nil || v.Period != "total" || v.Days != 0 || v.Hours != 0 || v.Per() != "total" {
		t.Fatalf("%+v %v", v, err)
	}
	if v, _ := (&Limit{Period: "month", Cost: 5}).Valid(); v.Period != "month" {
		t.Errorf("month: %+v", v)
	}
	// setting it starts it, a new cap keeps it, a period change starts anew
	now := time.Date(2026, 10, 10, 8, 0, 0, 0, time.UTC)
	if got := sinceOf(nil, v0("total"), now); !got.Equal(now) {
		t.Errorf("new total since %s", got)
	}
	if got := sinceOf(&Limit{Period: "total", Since: since}, v0("total"), now); !got.Equal(since) {
		t.Errorf("a new cap restarted it: %s", got)
	}
	if got := sinceOf(&Limit{Period: "month"}, v0("total"), now); !got.Equal(now) {
		t.Errorf("month to total since %s", got)
	}
	if got := sinceOf(&Limit{Period: "total", Since: since}, v0("month"), now); !got.IsZero() {
		t.Errorf("total to month since %s", got)
	}
}

func v0(period string) *Limit { return &Limit{Period: period, Cost: 1} }

// A day that starts at 4 moves every calendar window: at 02:00 on the 15th
// the day is the 14th's from 04:00, the week and the month are those the
// 14th is in, and with the start at 0 nothing moves.
func TestLimitWindowFollowsTheDayStart(t *testing.T) {
	t.Cleanup(func() { s := settings.Load(); s.DayStart = 0; settings.Save(s) })
	loc := time.FixedZone("X", 8*3600)
	at := func(d, h int) time.Time { return time.Date(2026, 9, d, h, 0, 0, 0, loc) }
	cases := []struct {
		period, start, name string
		now, from, to       time.Time
	}{
		{"day", "4", "day", at(15, 2), at(14, 4), at(15, 4)},
		{"day", "4", "day after", at(15, 4), at(15, 4), at(16, 4)},
		{"week", "4", "week starts Monday 4am", at(14, 2), at(7, 4), at(14, 4)}, // Mon 14th 02:00 is still Sunday's
		{"month", "4", "month", at(1, 2), time.Date(2026, 8, 1, 4, 0, 0, 0, loc), at(1, 4)},
		{"day", "0", "plain", at(15, 2), at(15, 0), at(16, 0)},
	}
	for _, c := range cases {
		n := int(c.start[0] - '0')
		s := settings.Load()
		s.DayStart = n
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		from, to := Window(c.period, c.now)
		if !from.Equal(c.from) || !to.Equal(c.to) || from.Location() != loc {
			t.Errorf("%s: Window(%s, %v) = %v..%v in %v, want %v..%v in %v", c.name, c.period, c.now, from, to, from.Location(), c.from, c.to, loc)
		}
	}
}

// A magpie set to a time zone of its own (JackyFill on X) renews a key's
// daily cap at that zone's midnight, as the Usage page cuts its days, not
// at the computer's: at 05:00 UTC on the 15th it is 22:00 on the 14th in
// Los Angeles, so the day began at its midnight on the 14th. A time asked
// in a zone of its own keeps it. Run under TZ=UTC and TZ=Pacific/Kiritimati.
func TestLimitWindowFollowsTheTimeZone(t *testing.T) {
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Skip(err)
	}
	zone := func(name string) {
		s := settings.Load()
		s.TimeZone = name
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { zone("") })
	now := time.Date(2026, 9, 15, 5, 0, 0, 0, time.UTC).In(time.Local)
	zone("America/Los_Angeles")
	from, to := Window("day", now)
	if want := time.Date(2026, 9, 14, 0, 0, 0, 0, la); !from.Equal(want) || !to.Equal(want.AddDate(0, 0, 1)) || from.Location() != time.Local {
		t.Errorf("set: day %v..%v in %v, want from %v in Local", from, to, from.Location(), want)
	}
	if from, _ := Window("month", now); !from.Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, la)) {
		t.Errorf("set: month from %v, want Los Angeles' Sep 1", from)
	}
	fixed := time.FixedZone("X", 8*3600)
	if from, _ := Window("day", now.In(fixed)); !from.Equal(time.Date(2026, 9, 15, 0, 0, 0, 0, fixed)) {
		t.Errorf("asked in a zone of its own: day from %v, want that zone's midnight", from)
	}
	zone("")
	y, m, d := now.Date()
	if from, _ := Window("day", now); !from.Equal(time.Date(y, m, d, 0, 0, 0, 0, time.Local)) {
		t.Errorf("unset: day from %v, want the computer's midnight", from)
	}
}

// A limit too small to be kept to the hundredth of a cent is the least
// there is, never none: rounded to 0 it let the key spend without end.
func TestATinyCostLimitIsStillALimit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clockAt(t, time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC))
	id, secret := addKey(t, "Nearly nothing")
	if _, err := Update("limit-key", Change{Key: id, Limit: &Limit{Period: "day", Cost: 0.00001}}); err != nil {
		t.Fatal(err)
	}
	if who, err := Check(secret); err != nil || !who.Limited() || who.Limit.Cost != 0.0001 {
		t.Fatalf("a key limited to $0.00001 a day has no limit: %+v %v", who.Limit, err)
	}
	k, err := IssueKey(Issue{TTL: time.Hour, Cost: 0.00004})
	if err != nil {
		t.Fatal(err)
	}
	if who, err := Check(k.Key); err != nil || !who.Limited() || who.Limit.Cost != 0.0001 {
		t.Fatalf("a key issued to spend $0.00004 has no limit: %+v %v", who.Limit, err)
	}
	// 0 is still none, and one that can be kept is kept as typed
	if l, err := (&Limit{Period: "day"}).Valid(); err != nil || l != nil {
		t.Fatal(l, err)
	}
	if l, err := (&Limit{Period: "day", Cost: 1.23456}).Valid(); err != nil || l.Cost != 1.2346 {
		t.Fatal(l, err)
	}
}
