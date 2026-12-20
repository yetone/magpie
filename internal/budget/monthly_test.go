package budget

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/usage"
)

// A month limit with its own reset (OoopsHh on X) counts from that reset,
// not from the 1st: a call before it is last month's, one after it this
// month's, and a key refused at its cap is told the next reset, a month
// on, with the row's status carrying the reset to show.
func TestMonthlyResetCountsFromItsOwnDay(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	now := time.Now().UTC().Truncate(time.Minute).Add(30 * time.Second)
	// the month renews an hour ago, today, in UTC
	rs := now.Add(-time.Hour).Truncate(time.Minute)
	if rs.Day() != now.Day() {
		rs = now.Truncate(time.Minute) // past midnight: renews at this minute
	}
	monthly := &access.MonthlyReset{Day: rs.Day(), Hour: rs.Hour(), Minute: rs.Minute(), Zone: "UTC"}
	access.Now = func() time.Time { return now.AddDate(0, 0, -40) }
	t.Cleanup(func() { access.Now = time.Now })
	if _, err := access.Update("add-key", access.Change{Name: "Own"}); err != nil {
		t.Fatal(err)
	}
	ks, _ := access.List()
	k := ks[0]
	if _, err := access.Update("limit-key", access.Change{Key: k.ID, Limit: &access.Limit{Period: "month", Tokens: 1000, Monthly: monthly}}); err != nil {
		t.Fatal(err)
	}
	ks, _ = access.List()
	k = ks[0]
	who := access.Identity{KeyID: k.ID, KeyName: k.Name, Limit: k.Limit, More: k.More}
	// before the reset: last month's, whatever the calendar month says
	Append(usage.Record{Time: rs.Add(-time.Minute), Provider: "p", Model: "m", Input: 1000, Status: 200, CallerKeyID: k.ID})
	if _, r := Reserve(who, -1, "", now); r != nil {
		t.Fatalf("a call before the month's own reset still counts: %v", r)
	}
	Append(usage.Record{Time: rs.Add(time.Second), Provider: "p", Model: "m", Input: 1000, Status: 200, CallerKeyID: k.ID})
	_, r := Reserve(who, -1, "", now)
	if r == nil {
		t.Fatal("a call after the month's own reset doesn't count")
	}
	next := time.Date(rs.Year(), rs.Month()+1, 1, rs.Hour(), rs.Minute(), 0, 0, time.UTC)
	next = next.AddDate(0, 0, min(rs.Day(), time.Date(next.Year(), next.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day())-1)
	if !r.Reset.Equal(next) || !strings.Contains(r.Error(), "for this month; it resets at "+next.Format("2006-01-02 15:04")) {
		t.Errorf("refused until %v (%s), want %v", r.Reset, r.Error(), next)
	}
	all := All(k, now)
	if len(all) != 1 || all[0].Monthly == nil || *all[0].Monthly != *monthly || !all[0].Start.Equal(rs) || all[0].Tokens != 1000 {
		t.Fatalf("status %+v", all)
	}
}
