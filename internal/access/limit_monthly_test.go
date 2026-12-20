package access

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A month limit with its own reset (OoopsHh on X) renews on that day,
// time and zone, as a provider key's spend cap with a custom reset does:
// day 31 is February's last day, and the window is the same instants
// whatever zone the clock is read in. Run under TZ=UTC and
// TZ=Pacific/Kiritimati.
func TestLimitMonthlyResetWindow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sh, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skip(err)
	}
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, sh) }
	l := &Limit{Period: "month", Cost: 5, Monthly: &MonthlyReset{Day: 31, Hour: 9, Minute: 30, Zone: "Asia/Shanghai"}}
	for _, c := range []struct {
		name            string
		now, from, till time.Time
	}{
		{"before February's last day", at(2027, 2, 28, 9, 0), at(2027, 1, 31, 9, 30), at(2027, 2, 28, 9, 30)},
		{"at it", at(2027, 2, 28, 9, 30), at(2027, 2, 28, 9, 30), at(2027, 3, 31, 9, 30)},
		{"a 30-day month", at(2027, 4, 15, 0, 0), at(2027, 3, 31, 9, 30), at(2027, 4, 30, 9, 30)},
		{"over the new year", at(2027, 1, 2, 0, 0), at(2026, 12, 31, 9, 30), at(2027, 1, 31, 9, 30)},
	} {
		for _, in := range []*time.Location{sh, time.UTC, time.FixedZone("far", 14*3600), time.Local} {
			from, till := l.Window(c.now.In(in))
			if !from.Equal(c.from) || !till.Equal(c.till) || from.Location() != in {
				t.Errorf("%s, asked in %v: %v – %v in %v, want %v – %v", c.name, in, from, till, from.Location(), c.from, c.till)
			}
		}
	}

	// no zone: Settings' time zone, as the provider's cap
	t.Cleanup(func() { s := settings.Load(); s.TimeZone = ""; settings.Save(s) })
	s := settings.Load()
	s.TimeZone = "America/Los_Angeles"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	la, _ := time.LoadLocation("America/Los_Angeles")
	l = &Limit{Period: "month", Cost: 5, Monthly: &MonthlyReset{Day: 15}}
	// 07:00 UTC on the 15th is still the 14th in Los Angeles
	from, till := l.Window(time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC).In(time.Local))
	if want := time.Date(2026, 11, 15, 0, 0, 0, 0, la); !from.Equal(want) || !till.Equal(time.Date(2026, 12, 15, 0, 0, 0, 0, la)) {
		t.Errorf("in Settings' zone: %v – %v, want from %v", from, till, want)
	}

	// a key reset inside its own month counts from then, as a calendar one
	l.Since = time.Date(2026, 12, 1, 0, 0, 0, 0, la)
	if from, _ := l.Window(time.Date(2026, 12, 10, 0, 0, 0, 0, la)); !from.Equal(l.Since) {
		t.Errorf("reset on the 1st: from %v", from)
	}
}

// A custom reset is a month limit's, in range, and kept as typed; a
// limit without one is the calendar month from the 1st, as before.
func TestLimitMonthlyResetValid(t *testing.T) {
	l, err := (&Limit{Period: "month", Tokens: 9, Monthly: &MonthlyReset{Day: 15, Hour: 9, Minute: 30, Zone: " Asia/Shanghai "}}).Valid()
	if err != nil || l.Monthly == nil || l.Monthly.Zone != "Asia/Shanghai" || l.Monthly.Day != 15 {
		t.Fatalf("%+v %v", l, err)
	}
	for _, bad := range []*MonthlyReset{{Day: 0}, {Day: 32}, {Day: 1, Hour: 24}, {Day: 1, Minute: 60}, {Day: 1, Zone: "Local"}, {Day: 1, Zone: "Mars/Olympus"}} {
		if _, err := (&Limit{Period: "month", Tokens: 9, Monthly: bad}).Valid(); err == nil {
			t.Errorf("accepted %+v", *bad)
		}
	}
	for _, p := range []string{"day", "week", "days", "total"} {
		if _, err := (&Limit{Period: p, Days: 3, Tokens: 9, Monthly: &MonthlyReset{Day: 15}}).Valid(); err == nil {
			t.Errorf("a %s limit took a monthly reset", p)
		}
	}
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if from, _ := (&Limit{Period: "month", Tokens: 9}).Window(at); from.Day() != 1 {
		t.Errorf("a month with no reset of its own starts %v", from)
	}
}

// A key's month from the 1st and its month from the 15th are two limits,
// each in its own window; an old key's limit reads and writes back with
// no reset of its own.
func TestLimitMonthlyResetKept(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clock := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	Now = func() time.Time { return clock }
	t.Cleanup(func() { Now = time.Now })
	old := `[{"id":"k1","name":"Old","secret":"sk-magpie-key-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","limit":{"period":"month","tokens":5000}}]`
	if err := os.MkdirAll(strings.TrimSuffix(Path(), "caller-keys.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update("rename-key", Change{Key: "k1", Name: "Older"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(Path()); strings.Contains(string(b), "monthly") {
		t.Fatalf("an old month limit was given a reset: %s", b)
	}
	one := 1
	own := &Limit{Period: "month", Cost: 20, Monthly: &MonthlyReset{Day: 15, Hour: 9, Zone: "UTC"}}
	if _, err := Update("limit-key", Change{Key: "k1", Limit: own, Index: &one}); err != nil {
		t.Fatalf("a month from the 15th beside a month from the 1st: %v", err)
	}
	keys, _ := List()
	ls := keys[0].Limits()
	if len(ls) != 2 || ls[0].Monthly != nil || ls[1].Monthly == nil || ls[1].Monthly.Day != 15 {
		t.Fatalf("kept %+v", ls)
	}
	if a, _ := ls[0].Window(clock); a.Day() != 1 {
		t.Errorf("the 1st's month starts %v", a)
	}
	if a, _ := ls[1].Window(clock); !a.Equal(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("the 15th's month starts %v", a)
	}
	// the same reset again is the same limit
	two := 2
	if _, err := Update("limit-key", Change{Key: "k1", Limit: own, Index: &two}); err == nil {
		t.Error("a second month from the 15th was taken")
	}
}
