package provider

// A usage window kept to its pace: the account is held once it has used
// more of the window than is free to use so far, and goes on once more is
// (chet030714 on X: stop when the green bar touches the gray line, go on
// when the line has moved, so the window lasts until it resets). A
// window's own choice, off by default, beside its fixed share or amount
// (account_caps.go) and with it where both are set: whichever comes first
// holds. The line is the one the Pace number and the card's gray tick are
// drawn by (paceLine), and the cards ask the same function whether it
// holds (WithWindowStarts).
//
// What is free so far goes by the window's length (paceLine.free):
//
// A window of a day or less frees its share as its time goes by. Held at
// the line itself, an account would be let go and held again with every
// request, so there is a step: held, it goes on once time is paceStep
// points past what was used. In the last paceLast points of the window
// nothing is held: what is left then is lost at the reset. Both are 6
// minutes of 5 hours.
//
// A longer window frees an even share of itself as each of its days
// begins, a seventh a day of 7 days, and what a day leaves stays free
// (#12135). Freed by the minute it stopped and started all day long: the
// step is over 3 hours of a week, and a share meant for the working day
// was freed through the night. So a day's work runs without a stop until
// its share is used up, and then waits for the next day. A day is 24
// hours counted from the window's own start: each begins at the time of
// day the window resets. On the last one everything left is free.
//
// Either way nothing is held under paceRoom points used: a short window
// that has just begun has freed nothing yet, so its first request would
// already be ahead, and a day of a month is less than that. And one used
// up is held till its reset, at its end too: nothing is left of it, and
// an account that goes on on credits would begin to spend them.
//
// When it goes on is known as soon as the reading is, unlike a fixed
// cap's: when more than what was used is free can be worked out
// (AheadUntil), so no new reading is needed to let it go.
//
// Not known is not ahead: a window with no reset, no length or no limit,
// or one that is over, holds nothing; nor does one whose reset slides with
// the time (Rolls), told by its vendor or found by its readings (slide).
// A reading not made again holds until its own time and no longer; one
// magpie has tried and failed to make again for paceUnread no longer
// holds. No account is kept to one turn at a time near its line, as near
// a fixed share (gateway/cap_near.go): a turn that takes it past costs a
// wait of minutes, or a little of the next day's share, not the rest of
// the window.

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	paceRoom   = 5.0            // points used below which a window is never ahead
	paceStep   = 2.0            // points time passes what was used by before a short window goes on
	paceLast   = 2.0            // points at the end of a short window in which nothing is held
	paceShort  = 24 * time.Hour // the longest window freed by the minute; a longer one is by the day
	paceUnread = time.Hour      // how long a reading that can't be made again still holds
)

// paceSeen is what the last reading of a window said of its pace, for the
// step (held, it stays held till its own time) and for finding a reset
// that slides. Only in memory: after a restart a window ahead when it was
// last read is held as before; one between the line and its step is let
// go, two points early at most; and a reset that slides is found again.
type paceSeen struct {
	line paceLine
	used float64
	at   time.Time // when it was read
	back time.Time // held until; zero when it wasn't
	// a reset that slides: where it was at the reading made at slideAt,
	// and how many readings in a row found it moved on with the time
	slideEnd, slideAt time.Time
	slid              int
}

// paces is each window's paceSeen, by the account or key (paceWho) and
// the window. Its lock is held for nothing but the map, and is taken
// under the allowances' own locks: nothing else is taken under it.
var paces struct {
	sync.Mutex
	m map[string]paceSeen
}

// paceWho is how an account's windows are known to paces: by the provider
// its card names and the account's user, or its key's KeyID.
func paceWho(card, ref string) string { return strings.ToLower(card + "/" + ref) }

// cardWho is paceWho of the account or key a card is of. A provider's
// only key has a card that names none.
func cardWho(q SubscriptionQuota) string {
	ref := q.User
	if q.Key != "" {
		ref = q.Key
	} else if ref == "" {
		if p, ok := storedPicks(q.Provider); ok && p.Key != "" {
			ref = keyID(p.Key)
		}
	}
	return paceWho(q.Provider, ref)
}

// paceSlideEvery is how far apart two readings are compared to find a
// reset that slides, well over quotaHistSlack, the slack they are
// compared with.
const paceSlideEvery = 2 * quotaHistSlack

// aheadWindows is q's windows, copied, each with where it stands on its
// pace: its line, and AheadUntil when it is ahead of it at now, whatever
// the user set, for routing and the GUI alike to go by where they keep the
// window to its pace. It is judged as of when it was read: what was used
// then against the time gone by then. The reading is kept for the next
// one only with keep: a page looking at the readings changes nothing.
func aheadWindows(q SubscriptionQuota, who string, now time.Time, keep bool) []QuotaWindow {
	if len(q.Windows) == 0 {
		return q.Windows
	}
	at := q.pacedAt(now)
	failed := q.ReadError != "" && !q.ReadDeferred
	ws := slices.Clone(q.Windows)
	paces.Lock()
	defer paces.Unlock()
	for i := range ws {
		w := &ws[i]
		w.AheadUntil, w.PaceFree, w.pace, w.pacedAt = nil, 0, paceLine{}, at
		line, ok := w.paceLine(at)
		if !ok {
			continue
		}
		key := who + "\x00" + WindowCapID(w.LineName()) + "\x00" + strings.ToLower(w.Model)
		was := paces.m[key]
		is := was
		is.line, is.used, is.at = line, w.Used, at
		is.back = was.judge(line, w.Used, at)
		if keep {
			is.slide(line.end, at, w.Used)
			// a reading that failed hands back an older one, which tells
			// nothing a newer didn't
			if !at.Before(was.at) {
				if paces.m == nil {
					paces.m = map[string]paceSeen{}
				}
				paces.m[key] = is
			}
		}
		if is.slid >= 2 {
			w.Rolls = true
			continue
		}
		w.pace = line
		if back := paceUntil(is.back, at, failed); back.After(now) {
			w.AheadUntil, w.PaceFree = &back, line.freeSaid(now)
		}
	}
	return ws
}

// pacedAt is when q was read, as far as its windows' time goes: now when
// it doesn't say.
func (q SubscriptionQuota) pacedAt(now time.Time) time.Time {
	for _, at := range []*time.Time{q.AsOf, q.ReadAt} {
		if at != nil && !at.After(now) {
			return *at
		}
	}
	return now
}

// paceUntil is until when a window held until back is held by a reading
// made at made: no longer than paceUnread after it once reading it again
// has failed.
func paceUntil(back, made time.Time, failed bool) time.Time {
	if end := made.Add(paceUnread); failed && back.After(end) {
		return end
	}
	return back
}

// judge is until when a window that runs along line is held, read at at
// with used of it used; zero when it isn't. was is what its last reading
// said.
func (was paceSeen) judge(line paceLine, used float64, at time.Time) time.Time {
	same := was.line.same(line)
	if same && was.used == used {
		return was.back // the same use on the same line says what it said
	}
	gone, ok := line.gone(at)
	switch {
	case !ok:
		return time.Time{}
	case used >= 100:
		return line.end // used up: till it resets, as the vendor holds it
	case used < paceRoom:
		return time.Time{}
	}
	// held before and no less used since. Less used is a reset taken early,
	// a credit or a bigger plan, and another start or end another window:
	// both are judged as if never held. A point is left to a vendor's
	// rounding
	still := same && was.back.After(at) && used > was.used-1
	if line.byDay() {
		switch back := line.dayPast(used); {
		case back.After(at):
			return back
		case still:
			return was.back
		}
		return time.Time{}
	}
	if gone >= 100-paceLast || used < gone && !still {
		return time.Time{} // under the line, and not held until a step under it
	}
	return line.at(min(used+paceStep, 100-paceLast))
}

// slide compares the window's reset, end as read at at, with where it was
// a while before: moved on by as long as has gone by, twice in a row,
// is a reset that slides, as a rolling window's does, and the window has
// no line. One nothing is used of tells nothing: a window that begins
// with its first request says its whole length till then.
func (s *paceSeen) slide(end, at time.Time, used float64) {
	if used <= 0 {
		s.slideEnd, s.slideAt, s.slid = time.Time{}, time.Time{}, 0
		return
	}
	if !s.slideAt.IsZero() && at.Sub(s.slideAt) < paceSlideEvery {
		return
	}
	if s.slideEnd.After(at) { // the window it was read of still ran
		moved := end.Sub(s.slideEnd)
		if moved > quotaHistSlack && (moved-at.Sub(s.slideAt)).Abs() <= quotaHistSlack {
			s.slid++
		} else {
			s.slid = 0
		}
	}
	s.slideEnd, s.slideAt = end, at
}

// ForgetPacesForTest forgets every window's last reading, as a restart
// does.
func ForgetPacesForTest() {
	paces.Lock()
	defer paces.Unlock()
	paces.m = nil
}

// aheadHeard is l once a reply told what is used of it (NoteCodexLimits),
// judged at now as a reading's window is.
func (l Limit) aheadHeard(who string, now time.Time) Limit {
	w := QuotaWindow{Name: l.Name, Model: l.Model, Used: l.Used, Span: l.Span}
	if !l.Resets.IsZero() {
		w.ResetsAt = &l.Resets
	}
	return l.paced(aheadWindows(SubscriptionQuota{Windows: []QuotaWindow{w}}, who, now, true)[0])
}

// paced is l with what w, its window, says of its pace.
func (l Limit) paced(w QuotaWindow) Limit {
	l.ahead, l.pace, l.pacedAt = time.Time{}, w.pace, w.pacedAt
	if w.AheadUntil != nil {
		l.ahead = *w.AheadUntil
	}
	return l
}

// unread is a, an allowance reading it again has failed for, with no
// window held by its pace longer than paceUnread after it was read.
func (a Allowance) unread() Allowance {
	out := slices.Clone(a)
	for i := range out {
		l := &out[i]
		l.ahead = paceUntil(l.ahead, l.pacedAt, true)
		l.pool = Allowance(l.pool).unread()
	}
	return out
}

// Paced says whether the user keeps the window named name to its pace.
func (c WindowCaps) Paced(name string) bool { return c.Paces[WindowCapID(name)] }

// aheadHeld is how a, as last known, is held for model by a window the
// user keeps to its pace that is ahead of it at now: the one that goes on
// last. nil when none is. A Claude account's extra usage (Limit.extra) is
// money, not a window of the plan, and has no pace.
func (a Allowance) aheadHeld(model string, caps WindowCaps, now time.Time) *CapHold {
	if len(caps.Paces) == 0 {
		return nil
	}
	var h *CapHold
	for _, l := range a.capLimits(strings.ToLower(model)) {
		if l.extra || !caps.Paced(l.Name) || !l.ahead.After(now) || h != nil && !l.ahead.After(h.Back) {
			continue
		}
		if _, ok := l.pace.gone(now); !ok {
			continue // the window is over
		}
		h = &CapHold{Used: l.Used, Cap: l.pace.freeSaid(now), Back: l.ahead, Window: l.Name, Own: true, Pace: true}
	}
	return h
}

// aheadOf is q's windows as aheadWindows has them for the account caps
// are of, or nil when the user keeps none to its pace.
func aheadOf(q SubscriptionQuota, caps WindowCaps, now time.Time) []QuotaWindow {
	if len(caps.Paces) == 0 {
		return nil
	}
	who := cardWho(q)
	if caps.user != "" { // a login's reading itself names no user
		who = paceWho(q.Provider, caps.user)
	}
	return aheadWindows(q, who, now, false)
}

// aheadReached is capReached for the windows the user keeps to their pace.
func aheadReached(q SubscriptionQuota, caps WindowCaps, now time.Time) bool {
	return slices.ContainsFunc(aheadOf(q, caps, now), func(w QuotaWindow) bool {
		return !w.Aside && w.Model == "" && w.AheadUntil != nil && caps.Paced(w.Name)
	})
}

// SetWindowPace keeps the window named window of the account ref of the
// subscription id to its pace, or with on false no longer. A share or an
// amount of its own stays as it is.
func SetWindowPace(id, ref, window string, on bool) error {
	return SetWindowPaces(id, ref, []string{window}, on)
}

// SetWindowPaces is SetWindowPace of several windows at once, as
// SetWindowCaps is of SetWindowCap.
func SetWindowPaces(id, ref string, windows []string, on bool) error {
	p, k, ws, err := windowsToCap(id, ref, windows)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(ws, func(w string) bool { return p.AccountWindowPaces[k][w] != on }) {
		return nil
	}
	all := normalWindowPaces(p.AccountWindowPaces) // its own copy
	if all == nil {
		all = map[string]map[string]bool{}
	}
	if all[k] == nil {
		all[k] = map[string]bool{}
	}
	for _, w := range ws {
		all[k][w] = on
	}
	p.AccountWindowPaces = normalWindowPaces(all)
	return Save(*p)
}

// windowsToCap is the provider id, the key its account ref's caps are kept
// by and the windows named, as WindowCapID has them.
func windowsToCap(id, ref string, windows []string) (p *Provider, k string, ws []string, err error) {
	for _, w := range windows {
		if w = WindowCapID(w); w == "" {
			return nil, "", nil, fmt.Errorf("name the usage window to cap")
		}
		ws = append(ws, w)
	}
	if len(ws) == 0 {
		return nil, "", nil, fmt.Errorf("name the usage window to cap")
	}
	p, err = Find(id)
	if err != nil {
		return nil, "", nil, err
	}
	if !p.TakesUsageCap() {
		return nil, "", nil, fmt.Errorf("%s has keys with no usage windows magpie reads, not subscription accounts with windows to cap", p.Name)
	}
	r, ok := p.accountRef(ref)
	if !ok {
		return nil, "", nil, fmt.Errorf("%s has no account %q", p.Name, ref)
	}
	return p, accountKey(r), ws, nil
}

// normalWindowPaces is m, copied, as it is kept: accounts and windows in
// lower case, only the windows kept to their pace; nil for none.
func normalWindowPaces(m map[string]map[string]bool) map[string]map[string]bool {
	var out map[string]map[string]bool
	for u, ws := range m {
		u = accountKey(u)
		for w, on := range ws {
			w = WindowCapID(w)
			if u == "" || w == "" || !on {
				continue
			}
			if out == nil {
				out = map[string]map[string]bool{}
			}
			if out[u] == nil {
				out[u] = map[string]bool{}
			}
			out[u][w] = true
		}
	}
	return out
}
