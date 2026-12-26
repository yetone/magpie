package provider

// A daily check-in, whichever vendor's: WorkBuddy's (workbuddy_checkin.go)
// and Trae CN's (trae_checkin.go). Each account in use is checked in once
// a Beijing day, except Qoder's campaigns and ZCode's gift plans,
// rechecked every 30 minutes but for a captcha, own-app or
// action_required answer, which waits on the user, and an ineligible one, which waits for the day
// (plugins#1926), and an answer that may be the vendor's day before
// (provisional, #3326), asked again every 30 minutes until a claim or an answer from noon on.
// The loop asks for a day from the time of day the user set on, the
// check-in's own (settings.CheckinAtOf) or every vendor's
// (settings.CheckinAt; checkinGate), else as the day turns.
// A press asks the vendor again for a done, inactive or ineligible one,
// and for an action_required one, which the user may have acted on since.
// What came of it is kept in the vendor's file by its key for reuse
// (see workbuddy_checkin.go for when a failure is tried again).

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// checkinAcct is an account checked in each day.
type checkinAcct struct {
	User     string
	On       bool
	key      string // its entry in the file; "" for one that can't be told apart
	provider string // the provider its card is under, which the user can switch off
	do       func(context.Context) WorkBuddyCheckin
}

// checkiner checks the accounts it lists in, keeping what came of it at
// path; mu keeps two check-ins (the loop and a press) from asking for one
// account at once.
type checkiner struct {
	path     string
	now      func() time.Time
	mu       *sync.Mutex
	by       string // the vendor, WorkBuddyCheckin.By; "" for WorkBuddy
	label    string // the vendor in the log
	recheck  bool   // its campaigns can change before the Beijing day ends
	accounts func() []checkinAcct
	// only, of a press for one account (CheckInAccount), is its key: the
	// others are neither asked nor said, and it is asked even while left
	// out of the daily check-in, whose switch it leaves as it is
	only string
}

// checkinRunner is a check-in the daily loop runs.
type checkinRunner interface {
	checkinNow(ctx context.Context, soon bool) []WorkBuddyCheckin
	clock() time.Time
}

// checkinRoundUnbounded marks plugin check-ins whose accounts have their own
// budgets and must not share the built-in round's two-minute deadline
type checkinRoundUnbounded interface {
	checkinRoundUnbounded()
}

func (c checkiner) clock() time.Time { return c.now() }

// checkinNow checks each account in use in for today that isn't yet, and
// keeps what came of it; soon, a failure is tried again without waiting
// out wbCheckinRetry. It says how every account stands, those it didn't
// ask as last kept.
func (c checkiner) checkinNow(ctx context.Context, soon bool) []WorkBuddyCheckin {
	if discoveryOff() {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	day := wbCheckinDay(now)
	st, err := readCheckins(c.path)
	if err != nil {
		// unknown, never empty: nothing is asked or written, the file
		// is left as it is, and each account says why
		return c.unread(now, err)
	}
	var out []WorkBuddyCheckin
	changed := false
	// one account signed in twice (the built-in and the plugin) is
	// checked in once
	asked := map[string]bool{}
	// and an account the user left out is not asked at all, by the loop
	// or a press (#1902)
	off := checkinOff()
	// nor, by Check in all, what the user left out of it (#9907)
	allOut, keysOut := checkinAllOut(ctx, c.by)
	gate := checkinGate(now, c.by)
	for _, a := range c.accounts() {
		if !a.On || a.key == "" || asked[a.key] || !c.reaches(a.key, off) {
			continue
		}
		if c.only == "" && (allOut || keysOut[a.key]) {
			continue
		}
		// nor, by the loop, one whose provider is switched off or removed
		// (leftAlone); a press still checks it in
		if !soon && leftAlone(a.provider) {
			continue
		}
		asked[a.key] = true
		prev, seen := st[a.key]
		// the loop asks for a day not yet asked from the user's time of
		// day on (checkinGate); a press asks at once
		if !soon && (!seen || prev.Day != day) && now.Before(gate) {
			if seen {
				prev.User, prev.By, prev.Name = a.User, c.by, checkinName(a.provider, a.User)
				out = append(out, prev.shown())
			}
			continue
		}
		settled := prev.settled(day, now, soon)
		// a press asks the vendor again for a done, inactive or
		// ineligible magpie saw no claim for: answered from the record,
		// a press never reached the vendor (#3326). A claim, and an
		// answer the user acts on (own-app, captcha), stand.
		if soon && prev.unclaimedAnswer() {
			settled = false
		}
		// nor an action_required: the user presses after doing on the
		// vendor's page what only they can (#9960), so the press asks
		// the vendor, while the loop leaves it for the day
		if soon && prev.Outcome == CheckinActionRequired {
			settled = false
		}
		// and the loop asks again an answer that may be the vendor's
		// day before (#3326), unless the vendor said when its day turns
		// (ValidUntil, held to in settled)
		if settled && prev.provisional() && prev.ValidUntil.IsZero() {
			settled = now.Sub(prev.At) < wbCheckinEvery
		}
		if c.recheck {
			// a captcha, own-app or action_required answer waits on the
			// user, in the vendor's app or page, so the loop leaves it
			// for the day: asked again every 30 minutes, ZCode's claim
			// only answered 3007 again, and the reporter's accounts went
			// on to 3012 (plugins#503). A press still asks.
			// An ineligible answer is about the account, not the day's
			// campaigns, so it waits for the day too, unless its until
			// (settled) says when to ask again: a free Qoder account
			// answered ineligible ten times in 4.5 hours (plugins#1926),
			// and ZCode's plan not offered yet says half an hour.
			// A failure held to its until waits it out (heldUntil).
			waits := prev.Outcome == CheckinCaptcha || prev.Outcome == CheckinOwnApp || prev.Outcome == CheckinActionRequired || prev.Outcome == CheckinIneligible || now.Before(prev.heldUntil())
			settled = settled && !soon && (waits || now.Sub(prev.At) < wbCheckinEvery)
			if prev.Checked() && !prev.ValidUntil.IsZero() {
				settled = settled && now.Before(prev.ValidUntil)
			}
		}
		if seen && settled {
			prev.User, prev.By, prev.Name = a.User, c.by, checkinName(a.provider, a.User)
			out = append(out, prev.shown())
			continue
		}
		// through the account's own proxy, else its provider's, as its
		// usage is read (loginQuota), never the global one past them: a
		// provider set to direct whose check-in went out through the
		// global proxy was refused there (#2777)
		r := a.do(ViaLogin(ctx, a.provider, a.User))
		r.Day, r.At = day, now
		// and how the days before ended, kept for the card's week
		if seen {
			r.Past = prev.pastBefore(day)
		}
		if r.Offline && seen && prev.Day == day && prev.Offline {
			r.Tries = prev.Tries + 1
		}
		r.Fails = r.failsAfter(prev, soon)
		switch {
		case r.Outcome == CheckinClaimed:
			r.Claimed = now
		case seen && prev.claimedOn(day):
			// a done after magpie's own claim is that claim, and says
			// what it gave: Qoder's recheck answers done with no credit,
			// and the card lost the morning's +N (Dark_Modest on Discord)
			r.Claimed = cmp.Or(prev.Claimed, prev.At)
			if r.Outcome == CheckinDone {
				r.Credit, r.Streak = cmp.Or(r.Credit, prev.Credit), cmp.Or(r.Streak, prev.Streak)
			}
		}
		st[a.key], changed = r, true
		r.User, r.By, r.Name, r.Asked = a.User, c.by, checkinName(a.provider, a.User), true
		out = append(out, r.shown())
	}
	if changed {
		if b, err := json.MarshalIndent(st, "", "  "); err == nil {
			if err := writePrivate(c.path, append(b, '\n')); err != nil {
				log.Printf("%s check-in: %v", c.label, err)
			} else {
				wroteCheckins(c.path, st)
			}
		}
	}
	return out
}

// checkinGate is when the loop first asks for the Beijing day now is on,
// for the check-in by: the first time of day its own time
// (settings.CheckinAtOf) names, else every vendor's (settings.CheckinAt),
// in the zone it was set in (the browser's, plugins#1346), else on now's
// clock (the computer's zone), at or after the day's start; the start
// when none is set (as before: as the day turns). Every Beijing day holds
// one, so a time set never skips one; on a day a clock change leaves
// without it, the start.
func checkinGate(now time.Time, by string) time.Time {
	at, zone := checkinAtOf(settings.Shared(), by, now.Location())
	return checkinGateAt(now, at, zone)
}

// checkinGateAt is checkinGate for the time of day at, read in zone.
func checkinGateAt(now time.Time, at string, zone *time.Location) time.Time {
	t := now.In(beijing)
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, beijing)
	h, m, ok := settings.Clock(at)
	if !ok {
		return start
	}
	l := start.In(zone)
	g := time.Date(l.Year(), l.Month(), l.Day(), h, m, 0, 0, l.Location())
	if g.Before(start) {
		g = time.Date(l.Year(), l.Month(), l.Day()+1, h, m, 0, 0, l.Location())
	}
	if !g.Before(start.AddDate(0, 0, 1)) {
		return start
	}
	return g
}

// checkinAtOf is the time of day the check-in by asks from, and the zone
// it is read in: its own (CheckinAtOf), else every vendor's (CheckinAt),
// each in the zone it was set in, else own.
func checkinAtOf(s settings.Settings, by string, own *time.Location) (string, *time.Location) {
	k := settings.CheckinKey(by)
	if at, ok := s.CheckinAtOf[k]; ok {
		return at, s.ClockIn(settings.ClockCheckinOf(k), own)
	}
	return s.CheckinAt, s.ClockIn(settings.ClockCheckin, own)
}

// SetCheckinAt sets the check-in by's own time of day (CheckinAtOf), as
// typed in zone (the browser's); at "" takes it away, so the check-in
// follows every vendor's time (CheckinAt) again.
func SetCheckinAt(by, at, zone string) error {
	at = strings.TrimSpace(at)
	if _, _, ok := settings.Clock(at); at != "" && !ok {
		return fmt.Errorf("a check-in's time of day must look like 09:00, not %q", at)
	}
	k := settings.CheckinKey(by)
	return settings.Edit(func(s *settings.Settings) error {
		of := maps.Clone(s.CheckinAtOf)
		delete(of, k)
		if at != "" {
			if of == nil {
				of = map[string]string{}
			}
			of[k] = at
		}
		if len(of) == 0 {
			of = nil
		}
		s.CheckinAtOf = of
		if at == "" {
			zone = ""
		}
		s.SetClockZone(settings.ClockCheckinOf(k), zone)
		return nil
	})
}

// checkinGated is a check-in runner that says which check-ins it runs
// (their By), for the loop to wake at each one's time of day.
type checkinGated interface {
	checkinBys() []string
}

func (c checkiner) checkinBys() []string { return []string{c.by} }

// nextCheckinGate is the earliest gate after now of the check-ins c runs;
// zero for none. A runner that doesn't say waits for every vendor's time.
func nextCheckinGate(c checkinRunner, now time.Time) time.Time {
	var gates []time.Time
	if g, ok := c.(checkinGated); ok {
		for _, by := range g.checkinBys() {
			gates = append(gates, checkinGate(now, by))
		}
	} else {
		s := settings.Shared()
		gates = append(gates, checkinGateAt(now, s.CheckinAt, s.ClockIn(settings.ClockCheckin, now.Location())))
	}
	var next time.Time
	for _, g := range gates {
		if g.After(now) && (next.IsZero() || g.Before(next)) {
			next = g
		}
	}
	return next
}

// unread is how the accounts checkinNow would look at stand while its file
// can't be read (err, logged by readCheckins): each failed with err, at
// now, so the loop tries again after wbCheckinRetry and a press says why;
// none was asked.
func (c checkiner) unread(now time.Time, err error) []WorkBuddyCheckin {
	var out []WorkBuddyCheckin
	listed := map[string]bool{}
	off := checkinOff()
	for _, a := range c.accounts() {
		if !a.On || a.key == "" || listed[a.key] || !c.reaches(a.key, off) {
			continue
		}
		listed[a.key] = true
		out = append(out, WorkBuddyCheckin{User: a.User, Name: checkinName(a.provider, a.User), By: c.by, Day: wbCheckinDay(now), At: now, Outcome: CheckinFailed, Msg: err.Error()})
	}
	return out
}

// reaches says whether a run of c asks the account at key: one the user
// left out (off) only by a press for it alone (only).
func (c checkiner) reaches(key string, off map[string]bool) bool {
	if c.only != "" {
		return key == c.only
	}
	return !off[key]
}

// checkinOff are the accounts left out of their vendor's daily check-in
// (settings.CheckinOff), by their entry in its file.
func checkinOff() map[string]bool {
	off := map[string]bool{}
	for _, k := range settings.Load().CheckinOff {
		off[k] = true
	}
	return off
}

// CheckinAccount is an account a daily check-in reaches, for Settings: its
// entry in its vendor's file (Key, which settings.CheckinOff names), the
// vendor (By, as WorkBuddyCheckin's), and whether it is checked in while
// its vendor's check-in is on (#1902, magicLaLa: 根据每个账号设置是否开启
// 自动签到).
type CheckinAccount struct {
	Key  string `json:"key"`
	By   string `json:"by"`
	User string `json:"user"`
	// Name is User by the name the user gave it (checkinName), "" for none
	Name string `json:"name,omitempty"`
	On   bool   `json:"on"`
}

// checkinName is the name the account user of the provider pid is shown
// by (AccountShownOf), "" when that is user itself: a check-in's row
// names it as the Usage page does (quentin_hsu on X).
func checkinName(pid, user string) string {
	if n := AccountShownOf(pid, user); n != user {
		return n
	}
	return ""
}

// CheckinAccounts are the accounts in use that each vendor's check-in
// reaches, WorkBuddy's, Trae CN's, MiniMax Code's, Qoder's and the
// plugins' that check in themselves, each once; asks nothing.
func CheckinAccounts() []CheckinAccount {
	cs := checkiners()
	off := checkinOff()
	var out []CheckinAccount
	seen := map[string]bool{}
	for _, c := range cs {
		var mine []CheckinAccount
		for _, a := range c.accounts() {
			if !a.On || a.key == "" || seen[c.by+"\x00"+a.key] {
				continue
			}
			seen[c.by+"\x00"+a.key] = true
			mine = append(mine, CheckinAccount{Key: a.key, By: c.by, User: a.User, Name: checkinName(a.provider, a.User), On: !off[a.key]})
		}
		sort.SliceStable(mine, func(i, j int) bool { return mine[i].User < mine[j].User })
		out = append(out, mine...)
	}
	return out
}

// checkiners are every vendor's check-in: WorkBuddy's, Trae CN's, MiniMax
// Code's, Qoder's, each plugin's that checks in itself and each relay's,
// with its name (a plugin's or relay's provider's, for
// WorkBuddyCheckin.Vendor; "" for a built-in).
func checkiners() []checkiner {
	cs, _ := namedCheckiners()
	return cs
}

func namedCheckiners() ([]checkiner, []string) {
	cs := []checkiner{
		newWBCheckiner().checkiner(),
		newTraeCheckiner(traeCheckinAccounts),
		newMiniMaxCheckiner(miniMaxCheckinAccounts),
		newQoderCheckiner(qoderCheckinAccounts, time.Now),
	}
	names := make([]string, len(cs))
	for _, p := range pluginCheckinProviders() {
		cs = append(cs, p.checkiner(time.Now))
		names = append(names, p.Name)
	}
	for _, p := range relayCheckinProviders() {
		cs = append(cs, p.checkiner(time.Now))
		names = append(names, p.Name)
	}
	return cs, names
}

// CheckInAccount checks one account in for today now, as a press of Check
// in now does for its vendor's (CheckinAccount's By and Key): asked again
// unless claimed today, even while left out of the daily check-in, and
// no switch changed (xiaowu_95660: 手动签到一次). It says how the account
// stands, or nothing for an account no check-in reaches.
func CheckInAccount(ctx context.Context, by, key string) []WorkBuddyCheckin {
	if key == "" {
		return nil
	}
	cs, names := namedCheckiners()
	for i, c := range cs {
		if c.by != by {
			continue
		}
		c.only = key
		rs := c.checkinNow(ctx, true)
		for j := range rs {
			if names[i] != "" {
				rs[j].Vendor = names[i]
			}
		}
		return rs
	}
	return nil
}
