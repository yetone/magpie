package provider

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Jiabubu on Discord: with a late check-in time, nothing said whether
// yesterday's or the day before's check-in had gone through; the record
// kept the last answer only. Each record now carries how the days before
// it ended (Past): a day's last answer, a day magpie didn't ask left out,
// at most checkinPastDays back, newest first, kept in the file across
// asks and read back onto the account's card.
func TestCheckinKeepsTheDaysBefore(t *testing.T) {
	claudeHome(t)
	// 13:00 Beijing, past checkinSureHour: no answer is provisional
	start := time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC)
	now := start
	day := func(n int) string { return wbCheckinDay(start.AddDate(0, 0, n)) }
	answer := map[string]WorkBuddyCheckin{}
	p := pluginCheckinProvider{ID: "fakeco", accounts: []pluginCheckinAcct{{User: "ann", On: true, key: "fakeco|ann", card: "fakeco", do: func(context.Context) WorkBuddyCheckin {
		return answer[wbCheckinDay(now)]
	}}}}
	c := p.checkiner(func() time.Time { return now })
	ask := func(n int, at time.Duration) WorkBuddyCheckin {
		t.Helper()
		now = start.AddDate(0, 0, n).Add(at)
		got := c.checkinNow(context.Background(), false)
		if len(got) != 1 {
			t.Fatalf("day %d: %+v", n, got)
		}
		return got[0]
	}
	answer[day(0)] = WorkBuddyCheckin{Outcome: CheckinClaimed, Credit: 5}
	if r := ask(0, 0); r.Past != nil {
		t.Fatalf("the first day has no days before: %+v", r.Past)
	}
	// day 1 fails, is tried again and fails again: its last answer stands
	answer[day(1)] = WorkBuddyCheckin{Outcome: CheckinFailed, Msg: "first"}
	ask(1, 0)
	answer[day(1)] = WorkBuddyCheckin{Outcome: CheckinFailed, Msg: "502 Bad Gateway"}
	if r := ask(1, 31*time.Minute); !r.Asked || r.Msg != "502 Bad Gateway" {
		t.Fatalf("day 1's retry: %+v", r)
	}
	// day 2 is never asked (the computer was off); day 3 is in already
	answer[day(3)] = WorkBuddyCheckin{Outcome: CheckinDone, Credit: 3}
	r := ask(3, 0)
	want := []CheckinPast{
		{Day: day(1), Outcome: CheckinFailed, Msg: "502 Bad Gateway"},
		{Day: day(0), Outcome: CheckinClaimed, Credit: 5},
	}
	if !reflect.DeepEqual(r.Past, want) {
		t.Fatalf("day 3's days before:\n got %+v\nwant %+v", r.Past, want)
	}
	// asked again the same day (a press), the days before stay as they were
	answer[day(3)] = WorkBuddyCheckin{Outcome: CheckinDone, Credit: 3}
	now = start.AddDate(0, 0, 3).Add(time.Hour)
	if got := c.checkinNow(context.Background(), true); len(got) != 1 || !got[0].Asked || !reflect.DeepEqual(got[0].Past, want) {
		t.Fatalf("a press the same day: %+v", got)
	}

	// read back onto the card, as the Usage page has it
	qs := markCheckins([]SubscriptionQuota{{Provider: "fakeco", User: "ann"}}, []checkinCard{{User: "ann", card: "fakeco", key: "fakeco|ann"}}, shownCheckins(pluginCheckinPath()), "plugin:fakeco")
	if qs[0].Checkin == nil || !reflect.DeepEqual(qs[0].Checkin.Past, want) {
		t.Fatalf("the card's check-in: %+v", qs[0].Checkin)
	}

	// a week on, day 3 is the only one of them left
	answer[day(10)] = WorkBuddyCheckin{Outcome: CheckinIneligible, Msg: "closed"}
	r = ask(10, 0)
	if want := []CheckinPast{{Day: day(3), Outcome: CheckinDone, Credit: 3}}; !reflect.DeepEqual(r.Past, want) {
		t.Fatalf("day 10's days before:\n got %+v\nwant %+v", r.Past, want)
	}
}

// pastBefore keeps the days before day only, newest first, each once, at
// most checkinPastDays back; a day that doesn't parse keeps none.
func TestCheckinPastBefore(t *testing.T) {
	r := WorkBuddyCheckin{Day: "2026-12-09", Outcome: CheckinFailed, Msg: "x", Past: []CheckinPast{
		{Day: "2026-12-09", Outcome: CheckinClaimed}, // a day twice: the record's own wins
		{Day: "2026-12-08", Outcome: CheckinDone},
		{Day: "2026-12-03", Outcome: CheckinDone},
		{Day: "2026-12-02", Outcome: CheckinDone}, // seven days before 12-09, eight before 12-10
		{Day: "2026-12-01", Outcome: CheckinDone},
	}}
	same := []CheckinPast{
		{Day: "2026-12-08", Outcome: CheckinDone},
		{Day: "2026-12-03", Outcome: CheckinDone},
		{Day: "2026-12-02", Outcome: CheckinDone},
	}
	if got := r.pastBefore("2026-12-09"); !reflect.DeepEqual(got, same) {
		t.Fatalf("the same day:\n got %+v\nwant %+v", got, same)
	}
	next := []CheckinPast{
		{Day: "2026-12-09", Outcome: CheckinFailed, Msg: "x"},
		{Day: "2026-12-08", Outcome: CheckinDone},
		{Day: "2026-12-03", Outcome: CheckinDone},
	}
	if got := r.pastBefore("2026-12-10"); !reflect.DeepEqual(got, next) {
		t.Fatalf("the next day:\n got %+v\nwant %+v", got, next)
	}
	if got := r.pastBefore("garbage"); got != nil {
		t.Fatalf("a day that doesn't parse: %+v", got)
	}
}
