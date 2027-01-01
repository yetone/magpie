package provider

import (
	"math"
	"time"
)

// Pace is how far w's use, read at readAt, is from an even pace through
// the window at now, in points of the window (fflake33 on Discord): what
// is used less the share of the window gone by. +12 is twelve points more
// used than an even pace would have used by now, so at this rate the
// window runs out before it resets; -8 is eight points to spare. ok is
// false for a window with no limit, one whose use comes back bit by bit
// (Rolls), one whose start or reset isn't known, or when now is outside it.
func (w QuotaWindow) Pace(readAt, now time.Time) (pace float64, ok bool) {
	line, ok := w.paceLine(readAt)
	if !ok {
		return 0, false
	}
	even, ok := line.gone(now)
	if !ok {
		return 0, false
	}
	return max(0, min(100, w.Used)) - even, true
}

// paceLine is an even pace through a window, from when it began to its
// reset: the line the Pace number is measured from, the card's gray tick
// is drawn at, and a window kept to its pace is held by (cap_pace.go).
type paceLine struct{ start, end time.Time }

// paceLine is w's, read at readAt. ok is false for a window that has none:
// no limit, one whose use comes back bit by bit (Rolls), or one whose
// start or reset isn't known.
func (w QuotaWindow) paceLine(readAt time.Time) (l paceLine, ok bool) {
	if w.Unlimited || w.Rolls {
		return paceLine{}, false
	}
	if w.StartsAt != nil && w.ResetsAt != nil {
		l, ok = paceLine{*w.StartsAt, *w.ResetsAt}, true // as its vendor says
	} else {
		l.start, l.end, ok = w.Bounds(readAt)
	}
	if !ok || !l.end.After(l.start) {
		return paceLine{}, false
	}
	return l, true
}

// gone is the share of the window's time gone by at now, 0-100; ok is
// false when now is outside it.
func (l paceLine) gone(now time.Time) (share float64, ok bool) {
	if now.Before(l.start) || !now.Before(l.end) {
		return 0, false
	}
	return 100 * float64(now.Sub(l.start)) / float64(l.end.Sub(l.start)), true
}

// at is when share of the window's time has gone by.
func (l paceLine) at(share float64) time.Time {
	return l.start.Add(time.Duration(float64(l.end.Sub(l.start)) * share / 100))
}

// byDay is whether the window's share is freed by the day, not by the
// minute (cap_pace.go): it runs longer than a day.
func (l paceLine) byDay() bool { return l.end.Sub(l.start) > paceShort }

// dayShare is the share of the window an even pace gives a day of it.
func (l paceLine) dayShare() float64 {
	return 100 * float64(paceShort) / float64(l.end.Sub(l.start))
}

// dayPast is when the day of the window begins by which more than used of
// it is free; for a window freed by the day.
func (l paceLine) dayPast(used float64) time.Time {
	// 30% of 10 days is its first three days' share, whatever a float
	// makes of the division
	days := math.Floor(used/l.dayShare() + 1e-9)
	return l.start.Add(time.Duration(days) * paceShort)
}

// free is the share of the window its pace has freed by now, 0-100: of a
// window of a day or less the share of its time gone by, of a longer one
// the even share of each of its days begun. ok is as gone's.
func (l paceLine) free(now time.Time) (share float64, ok bool) {
	gone, ok := l.gone(now)
	if !ok || !l.byDay() {
		return gone, ok
	}
	return min(100, l.dayShare()*float64(now.Sub(l.start)/paceShort+1)), true
}

// freeSaid is free as it is told, to a tenth and never 0: a held
// account's line on the cards, in the route log and in a refusal.
func (l paceLine) freeSaid(now time.Time) float64 {
	share, _ := l.free(now)
	return max(math.Floor(share*10)/10, MinCap)
}

// same is whether o is of the same window: vendors give a reset to the
// minute, or as seconds from the reading, so it moves a little from one
// reading to the next.
func (l paceLine) same(o paceLine) bool {
	return l.start.Sub(o.start).Abs() <= quotaHistSlack && l.end.Sub(o.end).Abs() <= quotaHistSlack
}

// Length is how long w runs: as its vendor said or its name says
// (windowSpan), else, for an Antigravity model's own window, which says
// neither, the 5 hours fetchAvailableModels gives it (modelSpan); 0 when
// not known.
func (w QuotaWindow) Length() time.Duration {
	if s := windowSpan(w); s > 0 {
		return s
	}
	if w.Family != "" && w.Model != "" {
		return modelSpan
	}
	return 0
}

// WithWindowPeriods is qs with each window's Period set where it is known,
// for the Usage table's columns; qs and its windows, which the caches
// share, are left as they were.
func WithWindowPeriods(qs []SubscriptionQuota) []SubscriptionQuota {
	out := make([]SubscriptionQuota, len(qs))
	for i, q := range qs {
		if len(q.Windows) > 0 {
			ws := make([]QuotaWindow, len(q.Windows))
			for j, w := range q.Windows {
				w.Period = int64(w.Length() / time.Second)
				ws[j] = w
			}
			q.Windows = ws
		}
		out[i] = q
	}
	return out
}

// WithWindowStarts is qs with each window's StartsAt set where its bounds
// are known, for the GUI's Pace number, AheadUntil on one ahead of its
// pace, both by what routing holds an account by (aheadWindows), and
// CanPace on one that can be kept to it; qs and its windows, which the
// caches share, are left as they were. A card of another magpie (From) is
// held by that one: it has only its starts.
func WithWindowStarts(qs []SubscriptionQuota, now time.Time) []SubscriptionQuota {
	out := make([]SubscriptionQuota, len(qs))
	for i, q := range qs {
		if len(q.Windows) > 0 {
			ws := aheadWindows(q, cardWho(q), now, false)
			for j := range ws {
				w := &ws[j]
				if start := w.pace.start; !start.IsZero() && w.StartsAt == nil {
					w.StartsAt = &start
				}
				if w.Rolls {
					w.StartsAt = nil // a plugin's said one, of a reset that slides
				}
				w.CanPace = q.From == "" && !w.Unlimited && !w.Rolls && !w.Extra && (!w.pace.start.IsZero() || w.Length() > 0)
				if q.From != "" {
					w.AheadUntil, w.PaceFree = nil, 0
				}
			}
			q.Windows = ws
		}
		out[i] = q
	}
	return out
}

// WithWindowStartsOf is m, an agent's accounts' readings by account, with
// each window's StartsAt set as WithWindowStarts sets it, for the time
// gone by on the Providers page's meters (fysly on X); m's own windows
// are left as they were.
func WithWindowStartsOf(m map[string]SubscriptionQuota, now time.Time) map[string]SubscriptionQuota {
	if m == nil {
		return nil
	}
	out := make(map[string]SubscriptionQuota, len(m))
	for u, q := range m {
		user := q.User
		q.User = u // a login's reading itself names none
		q = WithWindowStarts([]SubscriptionQuota{q}, now)[0]
		q.User = user
		out[u] = q
	}
	return out
}
