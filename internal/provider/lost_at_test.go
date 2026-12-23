package provider

import (
	"testing"
	"time"
)

// asterwyx on X: a token plan's five hours are only a speed limit, what
// is left of them at their reset is still there in the month. LostAt goes
// by the longer window, and by the five hours only where there is none.
func TestLostAtLeavesAFiveHourCapOut(t *testing.T) {
	now := time.Now()
	at := func(h float64) time.Time { return now.Add(time.Duration(h * float64(time.Hour))) }
	five, week, month := 5*time.Hour, 7*24*time.Hour, 30*24*time.Hour
	win := func(span time.Duration, used, resets float64) Limit {
		return Limit{Used: used, Span: span, Resets: at(resets)}
	}
	idle := func(span time.Duration) Limit { return Limit{Span: span} } // not started
	other := win(week, 20, 48)
	other.Model = "spark"
	expiring := win(month, 30, 480)
	expiring.RunsOut = at(30)
	creditsOnly := Limit{Used: 20, RunsOut: at(26)}
	alone := win(five, 20, 2)
	alone.partial = true
	left := 12.5
	cases := []struct {
		name string
		a    Allowance
		want time.Time
	}{
		{"five hours and month", Allowance{win(five, 10, .5), win(month, 60, 360)}, at(360)},
		{"the month's last hours", Allowance{win(five, 10, 4), win(month, 60, 2)}, at(2)},
		{"five hours not started, the month's last hours", Allowance{idle(five), win(month, 70, 10)}, at(10)},
		{"five hours, week and month", Allowance{win(five, 10, 2), win(week, 10, 48), win(month, 60, 360)}, at(48)},
		{"five hours alone", Allowance{win(five, 10, 2)}, at(2)},
		{"five hours alone, not started", Allowance{idle(five)}, at(5)},
		{"five hours read, a week maybe not", Allowance{alone}, time.Time{}},
		{"the month tells no reset", Allowance{win(five, 10, 2), {Used: 40}}, time.Time{}},
		{"the month not started", Allowance{win(five, 10, 2), idle(month)}, time.Time{}},
		{"the month tells no length", Allowance{win(five, 10, 2), {Used: 40, Resets: at(100)}}, at(100)},
		{"a week alone, not started", Allowance{idle(week)}, at(168)},
		{"the week is another model's", Allowance{win(five, 10, 2), other}, at(2)},
		{"credits in the month expire first", Allowance{win(five, 10, 2), expiring}, at(30)},
		{"credits that tell an expiry alone", Allowance{win(five, 10, 2), creditsOnly}, at(26)},
		{"a wallet beside the five hours", Allowance{win(five, 10, 2), {Balance: &left}}, at(2)},
		{"a day's quota is no cap", Allowance{win(24*time.Hour, 50, 9), win(month, 10, 480)}, at(9)},
		{"nothing read", nil, time.Time{}},
	}
	for _, c := range cases {
		if got := c.a.LostAt("gpt-5.6-sol", now); !got.Equal(c.want) {
			t.Errorf("%s: lost in %v, want %v", c.name, got.Sub(now), c.want.Sub(now))
		}
	}
}
