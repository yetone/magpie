package provider

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A key's spend cap (sparkling_lemur_62868 on Discord) is set by the key's
// id or name, kept by its fingerprint in lower case, and taken off with
// nil. A cap in all counts from when it was set, and keeps that start
// while it stays one in all, its amount changed; a cap a day or a month
// keeps none. A key the provider hasn't and a cap out of range are
// refused, and a key's value replaced keeps its cap.
func TestKeySpendCapSet(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-first", KeyName: "Team",
		Keys: []KeyAccount{{Name: "Spare", Key: "sk-spare"}}}); err != nil {
		t.Fatal(err)
	}
	first, spare := keyID("sk-first"), keyID("sk-spare")
	capOf := func(ref string) (SpendCap, bool) {
		t.Helper()
		p, err := Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		return p.KeySpendCap(ref)
	}
	if err := SetKeySpendCap("relay", "Team", &SpendCap{USD: 20, Period: SpendDay}); err != nil {
		t.Fatal(err)
	}
	if c, ok := capOf(strings.ToUpper(first)); !ok || c.USD != 20 || c.Period != SpendDay || !c.Since.IsZero() {
		t.Fatalf("Team's cap %+v %v", c, ok)
	}
	if _, ok := capOf(spare); ok {
		t.Fatal("Spare got a cap it wasn't given")
	}
	before := time.Now().UTC().Truncate(time.Second)
	if err := SetKeySpendCap("relay", spare, &SpendCap{USD: 100, Period: SpendTotal}); err != nil {
		t.Fatal(err)
	}
	c, ok := capOf(spare)
	if !ok || c.Period != SpendTotal || c.Since.Before(before) || c.Since.After(time.Now()) {
		t.Fatalf("Spare's cap in all %+v %v", c, ok)
	}
	// set in all a while back, raised: it still counts from then
	p, _ := Find("relay")
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p.KeySpendCaps[spare] = SpendCap{USD: 100, Period: SpendTotal, Since: since}
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := SetKeySpendCap("relay", "Spare", &SpendCap{USD: 150, Period: SpendTotal}); err != nil {
		t.Fatal(err)
	}
	if c, _ := capOf(spare); c.USD != 150 || !c.Since.Equal(since) {
		t.Fatalf("raised in all, it counts from %v, not %v: %+v", c.Since, since, c)
	}
	// a month: no start of its own; in all again counts from now
	if err := SetKeySpendCap("relay", spare, &SpendCap{USD: 150, Period: SpendMonth}); err != nil {
		t.Fatal(err)
	}
	if c, _ := capOf(spare); c.Period != SpendMonth || !c.Since.IsZero() {
		t.Fatalf("a month's cap %+v", c)
	}
	if err := SetKeySpendCap("relay", spare, &SpendCap{USD: 150, Period: SpendMonth,
		Monthly: &SpendMonthlyReset{Day: 17, Hour: 16, Minute: 30, Zone: " Asia/Shanghai "}}); err != nil {
		t.Fatal(err)
	}
	if c, _ := capOf(spare); c.Monthly == nil || *c.Monthly != (SpendMonthlyReset{Day: 17, Hour: 16, Minute: 30, Zone: "Asia/Shanghai"}) {
		t.Fatalf("the month's own reset %+v", c.Monthly)
	}
	for _, bad := range []SpendCap{{USD: 0, Period: SpendDay}, {USD: -1, Period: SpendDay}, {USD: MaxSpendCap + 1, Period: SpendDay}, {USD: 5, Period: "week"}} {
		if err := SetKeySpendCap("relay", spare, &bad); err == nil {
			t.Fatalf("%+v was taken", bad)
		}
	}
	if err := SetKeySpendCap("relay", "nobody", &SpendCap{USD: 1, Period: SpendDay}); err == nil {
		t.Fatal("a key the provider hasn't got a cap")
	}
	// the value replaced, the cap goes with the key
	if _, _, err := ReplaceKey("relay", first, "sk-first-2"); err != nil {
		t.Fatal(err)
	}
	if c, ok := capOf(keyID("sk-first-2")); !ok || c.USD != 20 {
		t.Fatalf("replaced, Team's cap %+v %v", c, ok)
	}
	if err := SetKeySpendCap("relay", "Team", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := capOf(keyID("sk-first-2")); ok {
		t.Fatal("the cap taken off is still there")
	}
}

// A day's cap counts from local midnight to the next, a month's from the
// 1st to the next month's, and one in all from its Since, never renewing.
func TestSpendCapWindow(t *testing.T) {
	loc := time.FixedZone("far", 13*3600)
	now := time.Date(2026, 12, 31, 23, 30, 0, 0, loc)
	s, r := SpendCap{USD: 1, Period: SpendDay}.Window(now)
	if !s.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, loc)) || !r.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, loc)) {
		t.Fatalf("day %v %v", s, r)
	}
	s, r = SpendCap{USD: 1, Period: SpendMonth}.Window(now)
	if !s.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, loc)) || !r.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, loc)) {
		t.Fatalf("month %v %v", s, r)
	}
	since := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	s, r = SpendCap{USD: 1, Period: SpendTotal, Since: since}.Window(now)
	if !s.Equal(since) || !r.IsZero() {
		t.Fatalf("in all %v %v", s, r)
	}
}

// A monthly cap may name its own reset day, time and zone (#8308): the
// current window begins at the latest such reset and ends at the next.
// Days 29-31 clamp to a shorter month instead of skipping it.
func TestSpendCapCustomMonthlyWindow(t *testing.T) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skip(err)
	}
	utc := time.UTC
	c := SpendCap{USD: 20, Period: SpendMonth, Monthly: &SpendMonthlyReset{
		Day: 17, Hour: 16, Minute: 30, Zone: "Asia/Shanghai",
	}}
	after := time.Date(2026, 11, 30, 12, 0, 0, 0, utc) // 20:00 in Shanghai
	start, reset := c.Window(after)
	if want := time.Date(2026, 11, 17, 16, 30, 0, 0, shanghai); !start.Equal(want) {
		t.Errorf("after reset: start %v, want %v", start, want)
	}
	if want := time.Date(2026, 12, 17, 16, 30, 0, 0, shanghai); !reset.Equal(want) {
		t.Errorf("after reset: reset %v, want %v", reset, want)
	}
	before := time.Date(2026, 11, 5, 2, 0, 0, 0, utc) // 10:00 in Shanghai
	start, reset = c.Window(before)
	if want := time.Date(2026, 10, 17, 16, 30, 0, 0, shanghai); !start.Equal(want) {
		t.Errorf("before reset: start %v, want %v", start, want)
	}
	if want := time.Date(2026, 11, 17, 16, 30, 0, 0, shanghai); !reset.Equal(want) {
		t.Errorf("before reset: reset %v, want %v", reset, want)
	}
	c.Monthly.Day = 31
	start, reset = c.Window(time.Date(2026, 2, 15, 0, 0, 0, 0, shanghai))
	if want := time.Date(2026, 1, 31, 16, 30, 0, 0, shanghai); !start.Equal(want) {
		t.Errorf("short month: start %v, want %v", start, want)
	}
	if want := time.Date(2026, 2, 28, 16, 30, 0, 0, shanghai); !reset.Equal(want) {
		t.Errorf("short month: reset %v, want %v", reset, want)
	}
}

// A custom reset belongs only to a monthly cap, and every part is checked.
func TestSpendCapCustomMonthlyValidation(t *testing.T) {
	good := SpendCap{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 31, Hour: 23, Minute: 59, Zone: "UTC"}}
	if err := checkSpendCap(good); err != nil {
		t.Fatalf("good custom reset: %v", err)
	}
	bad := []SpendCap{
		{USD: 5, Period: SpendDay, Monthly: &SpendMonthlyReset{Day: 1}},
		{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 0}},
		{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 32}},
		{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 1, Hour: 24}},
		{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 1, Minute: 60}},
		{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 1, Zone: "Mars/Olympus"}},
		{USD: 5, Period: SpendMonth, Monthly: &SpendMonthlyReset{Day: 1, Zone: "Local"}},
	}
	for _, c := range bad {
		if err := checkSpendCap(c); err == nil {
			t.Errorf("custom reset %+v was taken", c.Monthly)
		}
	}
}

// The CLI's words for a cap: an amount, $ or not, a period by any of its
// names, a day when none; off for none; anything else refused.
func TestParseSpendCap(t *testing.T) {
	for _, c := range []struct {
		amount, period string
		want           *SpendCap
	}{
		{"20", "", &SpendCap{USD: 20, Period: SpendDay}},
		{"$12.5", "monthly", &SpendCap{USD: 12.5, Period: SpendMonth}},
		{"100", "total", &SpendCap{USD: 100, Period: SpendTotal}},
		{"100", "all", &SpendCap{USD: 100, Period: SpendTotal}},
		{"off", "", nil},
	} {
		got, err := ParseSpendCap(c.amount, c.period)
		if err != nil || (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Fatalf("%q %q: %+v %v", c.amount, c.period, got, err)
		}
	}
	for _, bad := range [][2]string{{"--help", ""}, {"twenty", ""}, {"0", ""}, {"-5", ""}, {"5", "week"}, {"NaN", ""}, {"2000000", ""}} {
		if _, err := ParseSpendCap(bad[0], bad[1]); err == nil {
			t.Fatalf("%q %q was taken", bad[0], bad[1])
		}
	}
	// yuan is a currency of its own, parsed apart, and worked out in USD
	// only when it is saved
	for _, c := range []struct{ amount, period string }{{"¥140", ""}, {"140cny", "month"}, {"140 rmb", ""}, {"140元", "total"}} {
		got, err := ParseSpendCap(c.amount, c.period)
		if err != nil || got == nil || got.CNY == nil || *got.CNY != 140 || got.USD != 0 {
			t.Fatalf("%q %q: %+v %v", c.amount, c.period, got, err)
		}
	}
}

// A key's spend cap may be typed in yuan, the way its balance is: the cap
// holds the key at the amount's value in USD at the dollar's rate in yuan
// magpie last learned, and Rate keeps that rate so what the row shows stays
// what routing holds it at. A rate magpie never learned refuses a cap in
// yuan rather than guess, and a cap is in one currency, not both.
func TestKeySpendCapInYuan(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	old := cnyPerUSD
	cnyPerUSD = func() (float64, bool) { return 7.2, true }
	t.Cleanup(func() { cnyPerUSD = old })
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-first", KeyName: "Team"}); err != nil {
		t.Fatal(err)
	}
	yuan := 72.0
	if err := SetKeySpendCap("relay", "Team", &SpendCap{CNY: &yuan, Period: SpendDay}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	c, ok := p.KeySpendCap(KeyID("sk-first"))
	if !ok || c.CNY == nil || *c.CNY != 72 || math.Abs(c.USD-10) > 1e-9 || c.Rate != 7.2 {
		t.Fatalf("Team's cap in yuan %+v %v", c, ok)
	}
	if amount, cur := c.Amount(); amount != 72 || cur != "cny" {
		t.Fatalf("Amount() = %v %q, want 72 cny", amount, cur)
	}
	resetAt := SpendMonthlyReset{Day: 31, Hour: 16, Minute: 30, Zone: "Asia/Shanghai"}
	if err := SetKeySpendCap("relay", "Team", &SpendCap{CNY: &yuan, Period: SpendMonth, Monthly: &resetAt}); err != nil {
		t.Fatal(err)
	}
	p, err = Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	c, ok = p.KeySpendCap(KeyID("sk-first"))
	if !ok || c.CNY == nil || *c.CNY != 72 || c.USD != 10 || c.Rate != 7.2 || c.Monthly == nil || *c.Monthly != resetAt {
		t.Fatalf("custom monthly yuan cap after reload: %+v", c)
	}
	start, reset := c.Window(time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC))
	if !start.Equal(time.Date(2026, 1, 31, 8, 30, 0, 0, time.UTC)) || !reset.Equal(time.Date(2026, 2, 28, 8, 30, 0, 0, time.UTC)) {
		t.Fatalf("custom monthly yuan window: %v to %v", start, reset)
	}
	badReset := SpendMonthlyReset{Day: 32}
	if err := SetKeySpendCap("relay", "Team", &SpendCap{CNY: &yuan, Period: SpendMonth, Monthly: &badReset}); err == nil {
		t.Fatal("a cap in yuan accepted a reset on day 32")
	}
	// the CLI's words for yuan, saved through the same path
	parsed, err := ParseSpendCap("¥140", "month")
	if err != nil || parsed == nil || parsed.CNY == nil || *parsed.CNY != 140 {
		t.Fatalf("¥140 parsed %+v %v", parsed, err)
	}
	if err := SetKeySpendCap("relay", "Team", parsed); err != nil {
		t.Fatal(err)
	}
	p, _ = Find("relay")
	if c, ok = p.KeySpendCap(KeyID("sk-first")); !ok || math.Abs(c.USD-140.0/7.2) > 1e-9 || c.Rate != 7.2 {
		t.Fatalf("¥140 worked out %+v %v", c, ok)
	}
	// a rate never learned is no rate to count at
	cnyPerUSD = func() (float64, bool) { return 0, false }
	if err := SetKeySpendCap("relay", "Team", &SpendCap{CNY: &yuan, Period: SpendDay}); err == nil {
		t.Fatal("a cap in yuan was taken with no rate learned")
	}
	// and a cap is in one currency, not both
	if err := SetKeySpendCap("relay", "Team", &SpendCap{USD: 5, CNY: &yuan, Period: SpendDay}); err == nil {
		t.Fatal("a cap in both currencies was taken")
	}
}

// A day that starts at 4 moves a spend cap's day and month: at 02:00 on the
// 15th the cap's day began at 04:00 on the 14th.
func TestSpendCapWindowFollowsTheDayStart(t *testing.T) {
	t.Cleanup(func() { s := settings.Load(); s.DayStart = 0; settings.Save(s) })
	loc := time.FixedZone("X", 8*3600)
	at := func(m time.Month, d, h int) time.Time { return time.Date(2026, m, d, h, 0, 0, 0, loc) }
	for hour, want := range map[int][2]time.Time{0: {at(9, 15, 0), at(9, 16, 0)}, 4: {at(9, 14, 4), at(9, 15, 4)}} {
		s := settings.Load()
		s.DayStart = hour
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		from, to := SpendCap{USD: 1, Period: SpendDay}.Window(at(9, 15, 2))
		if !from.Equal(want[0]) || !to.Equal(want[1]) || from.Location() != loc {
			t.Errorf("start %d: day window %v..%v, want %v..%v", hour, from, to, want[0], want[1])
		}
	}
	st := settings.Load()
	st.DayStart = 4
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	from, to := SpendCap{USD: 1, Period: SpendMonth}.Window(at(10, 1, 2))
	if !from.Equal(at(9, 1, 4)) || !to.Equal(at(10, 1, 4)) {
		t.Errorf("month window %v..%v, want September from 04:00", from, to)
	}
}

// A magpie set to a time zone of its own (JackyFill on X) renews a key's
// spend cap at that zone's midnight: at 05:00 UTC on the 15th the day began
// at Los Angeles' midnight on the 14th. Run under TZ=UTC and
// TZ=Pacific/Kiritimati.
func TestSpendCapWindowFollowsTheTimeZone(t *testing.T) {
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
	from, to := SpendCap{USD: 1, Period: SpendDay}.Window(now)
	if want := time.Date(2026, 9, 14, 0, 0, 0, 0, la); !from.Equal(want) || !to.Equal(want.AddDate(0, 0, 1)) {
		t.Errorf("set: day %v..%v, want from %v", from, to, want)
	}
	zone("")
	y, m, d := now.Date()
	if from, _ := (SpendCap{USD: 1, Period: SpendDay}).Window(now); !from.Equal(time.Date(y, m, d, 0, 0, 0, 0, time.Local)) {
		t.Errorf("unset: day from %v, want the computer's midnight", from)
	}
}
