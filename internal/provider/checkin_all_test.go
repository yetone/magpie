package provider

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// What the user left out of Check in all (#9907, wxkwxk666 on X: 参与一键
// 签到) is asked nothing by a press under ForCheckinAll, the vendor's
// check-in left out whole or the one account; the daily check-in still
// checks it in.
func TestCheckinAllLeavesOut(t *testing.T) {
	signIn(t)
	f := &fakeWBCheckin{active: true}
	srv := f.serve(t)
	now := time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)
	c := wbCheckinFixture(t, srv, &now)
	all := ForCheckinAll(context.Background())

	if err := SetCheckinAll("", true, nil); err != nil {
		t.Fatal(err)
	}
	if rs := c.checkinNow(all, true); len(rs) != 0 {
		t.Fatalf("vendor left out, yet: %+v", rs)
	}
	if err := SetCheckinAll("", false, []string{"workbuddy|u1"}); err != nil {
		t.Fatal(err)
	}
	if rs := c.checkinNow(all, true); len(rs) != 0 {
		t.Fatalf("account left out, yet: %+v", rs)
	}
	if s, cl := f.counts(); s != 0 || cl != 0 {
		t.Fatalf("left out of Check in all, yet asked: status %d, claims %d", s, cl)
	}
	// the daily check-in isn't Check in all
	rs := c.checkinNow(context.Background(), false)
	if len(rs) != 1 || rs[0].Outcome != CheckinClaimed || !rs[0].Asked {
		t.Fatalf("daily check-in: %+v", rs)
	}
}

// SetCheckinAll sets one vendor's part alone: off leaves the vendor out
// and forgets its accounts' own entries, on takes it back with the
// accounts skipped, and another vendor's entries stay.
func TestSetCheckinAll(t *testing.T) {
	signIn(t)
	s := settings.Load()
	s.CheckinAllOff, s.CheckinAllOffBy = []string{"trae|x"}, []string{"plugin:autoclaw"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	want := func(off, by []string) {
		t.Helper()
		got := settings.Load()
		if !slices.Equal(got.CheckinAllOff, off) || !slices.Equal(got.CheckinAllOffBy, by) {
			t.Fatalf("checkinAllOff %q, checkinAllOffBy %q; want %q, %q", got.CheckinAllOff, got.CheckinAllOffBy, off, by)
		}
	}
	if err := SetCheckinAll("", false, []string{"workbuddy|u1"}); err != nil {
		t.Fatal(err)
	}
	want([]string{"trae|x", "workbuddy|u1"}, []string{"plugin:autoclaw"})
	if err := SetCheckinAll("", true, nil); err != nil {
		t.Fatal(err)
	}
	want([]string{"trae|x", "workbuddy|u1"}, []string{"plugin:autoclaw", "workbuddy"})
	if err := SetCheckinAll("", false, nil); err != nil {
		t.Fatal(err)
	}
	want([]string{"trae|x", "workbuddy|u1"}, []string{"plugin:autoclaw"})
	if err := SetCheckinAll("plugin:autoclaw", false, nil); err != nil {
		t.Fatal(err)
	}
	want([]string{"trae|x", "workbuddy|u1"}, nil)
}
