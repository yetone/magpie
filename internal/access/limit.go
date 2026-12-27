package access

import (
	"github.com/yetone/magpie/internal/dayzone"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"

	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Limit is a gateway key's budget for a window: a calendar one in local
// time (#585), a day from midnight, a week from Monday's midnight, a
// month from the 1st's or from a reset day of its own (Monthly); or a cycle of Days days (#1509, period "days")
// or of Hours hours (#2102, period "hours", a subscription's 5-hour
// window's pace), the first from when the limit was set, each next one a
// cycle after the last. Tokens counts each call's uncached input, output (reasoning
// included) and cache writes, and its cache reads too when CacheReads is
// set; Cost is an estimate in US dollars at the prices magpie shows on
// the Usage page, not a vendor's bill. A cap of 0 is no cap; a limit with
// neither is no limit.
type Limit struct {
	Period string `json:"period"`
	// Days is a "days" limit's cycle, 1 to MaxDays; 0 for the others.
	Days int `json:"days,omitempty"`
	// Hours is an "hours" limit's cycle, 1 to MaxHours; 0 for the others.
	Hours int `json:"hours,omitempty"`
	// Monthly is a "month" limit's own reset (OoopsHh on X): the day,
	// time and zone the month renews at, as a provider key's spend cap
	// keeps it. Nil for the calendar month from the 1st, as every limit
	// from before it.
	Monthly    *MonthlyReset `json:"monthly,omitempty"`
	Tokens     int64         `json:"tokens,omitempty"`
	Cost       float64       `json:"cost,omitempty"`
	CacheReads bool          `json:"cacheReads,omitempty"`
	// Since is magpie's, never the caller's (Update sets it): for "days"
	// and "hours", when the first cycle began, the limit set or last reset; for a
	// calendar period, when it was last reset, so a call before it in
	// the same window doesn't count. Zero for a calendar limit never
	// reset, as every limit from before #1509 is.
	Since time.Time `json:"since,omitzero"`
	// Models scope the limit to some models (zola_xynb on X: a cap for
	// one model or one provider under one key): "<provider>/<model>" or
	// "<provider>/*", as a key's models are written. The limit counts
	// only the key's calls a model of them answered, and holds only
	// requests that would go to one: a routing group goes on to its
	// members outside it. None, the whole key, as every limit from
	// before this.
	Models []string `json:"models,omitempty"`
	// Account and AccountWindow are an "account" limit's window
	// (ljayic on X): the window of that name ("5h", "Weekly") of one
	// subscription account ("codex/me@example.com", as a key's accounts
	// are written), so the key's budget starts again when the account's
	// does. Empty for the others.
	Account       string `json:"account,omitempty"`
	AccountWindow string `json:"accountWindow,omitempty"`
	// UsedPct is an "account" limit's stop (pppuuu on Discord): the key
	// is refused once the account's window is UsedPct percent used, as
	// the vendor last reported it, whatever the key itself has spent, so
	// the rest is left for the account's owner. 1 to 100; 0 for none and
	// for every other period. A reading magpie doesn't have holds the key
	// too (budget's refusal says so): a key limit fails closed.
	UsedPct int `json:"usedPct,omitempty"`
}

// MonthlyReset is the day, time and zone a monthly limit renews at:
// provider.SpendMonthlyReset, so a key's limit and a provider key's spend
// cap renew by the same rule. Day 29 to 31 is a shorter month's last day;
// an empty Zone is Settings' time zone.
type MonthlyReset = provider.SpendMonthlyReset

// Scoped: l counts only some models' calls (Limit.Models).
func (l *Limit) Scoped() bool { return l != nil && len(l.Models) > 0 }

// Scope is l's models as one string, the same for the same models in any
// order or letter case; "" for the whole key.
func (l *Limit) Scope() string {
	if !l.Scoped() {
		return ""
	}
	ms := make([]string, len(l.Models))
	for i, m := range l.Models {
		ms[i] = strings.ToLower(m)
	}
	slices.Sort(ms)
	return strings.Join(ms, ",")
}

// MaxLimits is how many limits one key can have (#2227).
const MaxLimits = 5

// MaxLimitModels is how many models one limit can count.
const MaxLimitModels = 50

// Limits are k's limits, its Limit first; none for a key with no limit.
// Each holds the key on its own: a request passes only while all of them
// have something left.
func (k Key) Limits() []*Limit { return limitsOf(k.Limit, k.More) }

// Limits are the limits who's key holds it to, as Key.Limits.
func (who Identity) Limits() []*Limit { return limitsOf(who.Limit, who.More) }

func limitsOf(first *Limit, more []Limit) []*Limit {
	var out []*Limit
	if first.Limited() {
		out = append(out, first)
	}
	for i := range more {
		if more[i].Limited() {
			out = append(out, &more[i])
		}
	}
	return out
}

// limitList is a copy of k's limits, to change and set back.
func (k *Key) limitList() []Limit {
	var out []Limit
	for _, l := range k.Limits() {
		out = append(out, *l)
	}
	return out
}

// setLimits keeps ls as k's limits: the first as Limit, so a magpie from
// before #2227 still holds the key to it, the rest as More.
func (k *Key) setLimits(ls []Limit) {
	k.Limit, k.More = nil, nil
	if len(ls) > 0 {
		first := ls[0]
		k.Limit = &first
		k.More = slices.Clone(ls[1:])
	}
	if len(k.More) == 0 {
		k.More = nil
	}
}

// sameWindow: l and o count in the same window, so two limits of one key
// that do are one limit with two caps.
func (l *Limit) sameWindow(o *Limit) bool {
	return l.Period == o.Period && l.Days == o.Days && l.Hours == o.Hours && sameReset(l.Monthly, o.Monthly) &&
		strings.EqualFold(l.Account, o.Account) && provider.WindowCapID(l.AccountWindow) == provider.WindowCapID(o.AccountWindow)
}

// sameReset: a and b renew a month at the same time, the calendar's 1st
// when both are nil.
func sameReset(a, b *MonthlyReset) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// sameLimit: l and o count the same calls in the same window, so a key
// with both would have one limit twice. Limits of other models in one
// window are each their own.
func (l *Limit) sameLimit(o *Limit) bool {
	return l.sameWindow(o) && l.Scope() == o.Scope()
}

// Periods are the windows a limit can be set for.
//
// "account" follows one subscription account's window (Account,
// AccountWindow): it starts and resets when that window does, as the
// account's last reading tells. "total" never resets by the calendar: it
// counts from when it was set, or last reset, and only a reset starts it
// again.
var Periods = []string{"day", "week", "month", "days", "hours", "account", "total"}

// MaxDays is the longest "days" cycle, ten years.
const MaxDays = 3650

// MaxHours is the longest "hours" cycle, a year; a longer one is a
// "days" cycle.
const MaxHours = 8760

// cycle is a "days" or "hours" limit's cycle, 0 for a calendar one.
func (l *Limit) cycle() time.Duration {
	switch l.Period {
	case "days":
		return time.Duration(min(max(l.Days, 1), MaxDays)) * 24 * time.Hour
	case "hours":
		return time.Duration(min(max(l.Hours, 1), MaxHours)) * time.Hour
	}
	return 0
}

// Limited: l caps something.
func (l *Limit) Limited() bool { return l != nil && (l.Tokens > 0 || l.Cost > 0 || l.UsedPct > 0) }

// Valid is l as it is kept: nil for no limit, an error for one that
// can't be. Since is left as it came; Update decides it.
func (l *Limit) Valid() (*Limit, error) {
	if l == nil {
		return nil, nil
	}
	if l.Tokens < 0 || l.Cost < 0 || math.IsNaN(l.Cost) || math.IsInf(l.Cost, 0) {
		return nil, errors.New("A limit can't be negative")
	}
	if l.UsedPct < 0 || l.UsedPct > 100 {
		return nil, errors.New("A limit's stop at the account's use is a whole percent from 1 to 100")
	}
	if l.UsedPct > 0 && l.Period != "account" {
		return nil, errors.New("Only a limit that follows an account's window can stop at a share of that window's use")
	}
	if !l.Limited() {
		return nil, nil
	}
	v := *l
	if v.Period == "" {
		v.Period = "day"
	}
	switch v.Period {
	case "day", "week", "month", "total":
		v.Days, v.Hours = 0, 0
	case "account":
		v.Days, v.Hours = 0, 0
		v.Account, v.AccountWindow = strings.TrimSpace(v.Account), strings.TrimSpace(v.AccountWindow)
		if pid, user, ok := strings.Cut(v.Account, "/"); !ok || pid == "" || user == "" || v.AccountWindow == "" {
			return nil, errors.New("A limit that follows an account's window names the account, like codex/me@example.com, and the window, like 5h")
		}
	case "days":
		v.Hours = 0
		if v.Days < 1 || v.Days > MaxDays {
			return nil, fmt.Errorf("A limit's cycle is a whole number of days from 1 to %d", MaxDays)
		}
	case "hours":
		v.Days = 0
		if v.Hours < 1 || v.Hours > MaxHours {
			return nil, fmt.Errorf("A limit's cycle is a whole number of hours from 1 to %d", MaxHours)
		}
	default:
		return nil, errors.New("A limit's period is day, week, month, total, every N days, every N hours or an account's window")
	}
	if v.Period != "account" {
		v.Account, v.AccountWindow = "", ""
	}
	if v.Monthly != nil {
		if v.Period != "month" {
			return nil, errors.New("A custom reset is for a monthly limit")
		}
		r := *v.Monthly
		r.Zone = strings.TrimSpace(r.Zone)
		if err := r.Check("A monthly limit"); err != nil {
			return nil, err
		}
		v.Monthly = &r
	}
	// never to 0, which is no limit at all: the least there is
	if v.Cost = math.Round(v.Cost*1e4) / 1e4; l.Cost > 0 {
		v.Cost = max(v.Cost, 1e-4)
	}
	ms, err := CleanModels(v.Models)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if m == NoModels {
			// a key's "no model" counts nothing: a limit names what it counts
			return nil, errors.New("A limit counts models or providers, like openai/* or openai/gpt-5: " + m)
		}
		if strings.HasPrefix(strings.ToLower(m), "group/") || strings.HasPrefix(strings.ToLower(m), "auto/") {
			return nil, errors.New("A limit counts models or providers, like openai/* or openai/gpt-5, not a routing group: " + m)
		}
	}
	if len(ms) > MaxLimitModels {
		return nil, fmt.Errorf("A limit can count at most %d models", MaxLimitModels)
	}
	v.Models = ms
	return &v, nil
}

// Per is the window as a sentence ends it: "day", "week", "month",
// "total", "10-day cycle", "5-hour cycle" or "codex/me@example.com 5h
// window".
func (l *Limit) Per() string {
	switch l.Period {
	case "account":
		return l.Account + " " + l.AccountWindow + " window"
	case "days":
		return fmt.Sprintf("%d-day cycle", l.Days)
	case "hours":
		return fmt.Sprintf("%d-hour cycle", l.Hours)
	}
	return l.Period
}

// Counts says a call model answered ("<provider>/<model>") counts toward
// l: every call for a limit of the whole key.
func (l *Limit) Counts(model string) bool {
	return !l.Scoped() || ModelAllowed(l.Models, model)
}

// sinceOf is the Since a limit set as next keeps, with prev the key's
// limit before: its own while the period and cycle stay the same (a new
// cap doesn't restart the window), else a new cycle from now for "days"
// and "hours" and for "total" and "account" (an account's window counts
// from when the limit was set, the calls before it in that window
// aside), and none for a calendar period.
func sinceOf(prev, next *Limit, now time.Time) time.Time {
	cyclic := next.cycle() > 0 || next.Period == "total" || next.Period == "account"
	if prev != nil && prev.sameWindow(next) && (!cyclic || !prev.Since.IsZero()) {
		return prev.Since
	}
	if cyclic {
		return now
	}
	return time.Time{}
}

// epoch is where a cycle written by hand without a Since runs from.
var epoch = time.Unix(0, 0)

// Window is the window l counts in at now, in now's location: when it
// began and when the next begins. A "days" or "hours" cycle is counted
// in absolute time, 24h a day whatever the clocks do, so a restart or a change of
// time zone or summer time keeps it; one with no Since runs from the Unix
// epoch. A month with its own reset (Monthly) runs from that reset. A
// calendar window starts at Since instead when the key was reset in it.
func (l *Limit) Window(now time.Time) (start, reset time.Time) {
	loc := now.Location()
	if l.Period == "account" {
		return l.accountWindow(now)
	}
	if l.Period == "total" {
		// counted from when it was set or reset (a hand-written one with
		// no Since, from the epoch), and never ends: the reset a refusal
		// names is a hundred years off
		start = l.Since
		if start.Before(epoch) {
			start = epoch
		}
		return start.In(loc), start.AddDate(100, 0, 0).In(loc)
	}
	if n := l.cycle(); n > 0 {
		anchor := l.Since
		if anchor.Before(epoch) {
			anchor = epoch
		}
		if now.Before(anchor) { // the clock was set back past the start
			return anchor.In(loc), anchor.Add(n).In(loc)
		}
		start = anchor.Add(now.Sub(anchor) / n * n)
		return start.In(loc), start.Add(n).In(loc)
	}
	if l.Period == "month" && l.Monthly != nil {
		start, reset = l.Monthly.Window(now)
	} else {
		start, reset = Window(l.Period, now)
	}
	if l.Since.After(start) && l.Since.Before(reset) {
		start = l.Since.In(loc)
	}
	return start, reset
}

// Window is the calendar window of period that now is in, in now's
// location: its start and when the next begins.
func Window(period string, now time.Time) (start, reset time.Time) {
	// a day that starts after midnight (settings.DayStart) moves the
	// calendar: the week and the month begin at that hour too. Asked in
	// this computer's zone, the days are Settings' time zone's (JackyFill
	// on X): the Usage page's.
	home := now.Location()
	s := settings.Shared()
	base := home
	if home == time.Local {
		base = s.Location()
	}
	loc := dayzone.Shift(base, s.DayStart)
	now = now.In(loc)
	y, m, d := now.Date()
	defer func() { start, reset = start.In(home), reset.In(home) }()
	switch period {
	case "week":
		back := (int(now.Weekday()) + 6) % 7 // days since Monday
		start = time.Date(y, m, d-back, 0, 0, 0, 0, loc)
		return start, time.Date(y, m, d-back+7, 0, 0, 0, 0, loc)
	case "month":
		return time.Date(y, m, 1, 0, 0, 0, 0, loc), time.Date(y, m+1, 1, 0, 0, 0, 0, loc)
	default:
		return time.Date(y, m, d, 0, 0, 0, 0, loc), time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	}
}

// accountWindow is an "account" limit's window at now: the account's own,
// from its last reading (provider.AccountWindow), begun no earlier than
// the limit was set or reset.
//
// When that window isn't known (no reading, the read failing, its reset
// passed with no reading since), reset is zero, "unknown", and the
// window is taken to have begun at the latest time known to be no later
// than its real start: the reset that passed, else when the limit was
// set or reset. That counts every call of the real window and maybe a
// few before it, never fewer: the key is held a little early rather
// than let through on a guess, and it is never reset on one. It starts
// again once a reading tells the new window.
func (l *Limit) accountWindow(now time.Time) (start, reset time.Time) {
	loc := now.Location()
	s, end, known := provider.AccountWindow(l.Account, l.AccountWindow, now)
	since := l.Since
	if since.Before(epoch) {
		since = epoch
	}
	if !known {
		start = since
		if s.After(start) && !s.After(now) {
			start = s
		}
		return start.In(loc), time.Time{}
	}
	start = s
	if since.After(start) && since.Before(end) {
		start = since
	}
	return start.In(loc), end.In(loc)
}
