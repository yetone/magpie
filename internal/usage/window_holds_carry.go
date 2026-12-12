package usage

// A window's whole across its reset (Musikrv77852 on X): the week's reset
// leaves nothing used, so nothing to scale, and the card lost its figure
// until the new week was used past provider.HoldsFloor. The last whole
// told for each account's window is kept (window-holds.json) and shown,
// marked as the previous window's (WindowHolds.PrevAt), until the new
// window tells its own. It is every provider's, as the reckoning is.
//
// A window's whole within the window too (Norethcy on X): Kiro's month
// used up, its calls went on on a re:Invent bonus, and the month's figure
// turned to "not enough data" (HoldsCredits), as a call in it may have
// been paid from the bonus. The last whole told while the window still had
// some left (carried.Left) is shown instead, with when it was reckoned
// (WindowHolds.AsOf), until the window starts again. Not one told at 100%:
// by the first reading of none the bonus may already have paid for calls
// since the last reading of some, so a figure then may mix the two. Every
// window that goes on past its share on something else is the same: Kimi
// Code's booster, GLM's booster packs, Claude's extra usage.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

type carried struct {
	Holds provider.WindowHolds `json:"holds"`
	End   time.Time            `json:"end"` // when the window it was reckoned in ended
	At    time.Time            `json:"at"`  // when it was last reckoned
	// Left is the last whole told while the window had some left, for
	// the same window once its calls may have been paid otherwise
	Left *keptFigure `json:"left,omitempty"`
}

type keptFigure struct {
	Holds provider.WindowHolds `json:"holds"`
	End   time.Time            `json:"end"`
	At    time.Time            `json:"at"`
}

// sameFigure is whether a and b are one figure, as far as keeping goes.
func sameFigure(a, b provider.WindowHolds) bool {
	return a.Tokens == b.Tokens && a.Cost == b.Cost
}

// sameWindow is whether ends a and b are one window's of w: apart by no
// more than a jitter in the vendor's clock.
func sameWindow(w provider.QuotaWindow, a, b time.Time) bool {
	d := a.Sub(b)
	if d < 0 {
		d = -d
	}
	return d <= max(time.Minute, windowGap(w)/2)
}

var carry struct {
	sync.Mutex
	path    string
	m       map[string]carried
	dirty   bool
	wroteAt time.Time
}

func carryPath() string { return filepath.Join(filepath.Dir(provider.Path()), "window-holds.json") }

// carryLoad is the kept figures; a file that doesn't parse is no figures
// (they are only a fallback), and is written over when the next is told.
func carryLoad() map[string]carried {
	if p := carryPath(); carry.m == nil || carry.path != p {
		// a new file has never been written: what was last written went to
		// the old one, so the next save mustn't wait on it
		carry.path, carry.m, carry.dirty, carry.wroteAt = p, map[string]carried{}, false, time.Time{}
		if b, err := os.ReadFile(p); err == nil {
			var m map[string]carried
			if json.Unmarshal(b, &m) == nil && m != nil {
				carry.m = m
			}
		}
	}
	return carry.m
}

func carrySave(now time.Time) {
	if !carry.dirty || now.Sub(carry.wroteAt) < 30*time.Second {
		return
	}
	b, err := json.Marshal(carry.m)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(carry.path), 0o700)
	tmp, err := os.CreateTemp(filepath.Dir(carry.path), ".window-holds-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), carry.path) != nil {
		os.Remove(tmp.Name())
		return
	}
	carry.dirty, carry.wroteAt = false, now
}

func carryKey(card, user, line string) string {
	return card + "\\x00" + strings.ToLower(user) + "\\x00" + line
}

func init() { provider.KeptWhole = keptWhole }

// keptWhole is the last whole told for an account's window, for routing
// to weigh its five hours against its week by (provider.ShortRatio); nil
// when none was.
func keptWhole(card, user, line string) *provider.WindowHolds {
	if user == "" {
		return nil
	}
	carry.Lock()
	defer carry.Unlock()
	c, ok := carryLoad()[carryKey(card, user, line)]
	if !ok {
		return nil
	}
	h := c.Holds
	return &h
}

// carryHolds is qs with each window that tells its whole noted, and each
// that can't yet (HoldsLow, HoldsNoneRouted) given the whole of an earlier
// window of the same account, if one was told. One whose calls may have
// been paid otherwise (HoldsCredits), or that is used up and goes on past
// it on something else (Credits), is given the last whole told in the same
// window while it had some left, if one was. qs is left as it is.
func carryHolds(qs []provider.SubscriptionQuota, now time.Time) []provider.SubscriptionQuota {
	carry.Lock()
	defer carry.Unlock()
	m := carryLoad()
	out := qs
	cloned := map[int]bool{}
	set := func(i, j int, h provider.WindowHolds) {
		if !cloned[i] {
			out = append([]provider.SubscriptionQuota(nil), out...)
			out[i].Windows = append([]provider.QuotaWindow(nil), qs[i].Windows...)
			cloned[i] = true
		}
		out[i].Windows[j].Holds, out[i].Windows[j].HoldsWhy = &h, ""
	}
	for i, q := range qs {
		if q.User == "" || q.Error != "" || q.From != "" {
			continue
		}
		at := readAtOf(q, now)
		for j, w := range q.Windows {
			// used up with the account going on past it: a whole told now
			// may count calls something else paid for
			spilled := w.Holds != nil && w.Credits && w.Used >= 100
			paidOtherwise := w.Holds == nil && w.HoldsWhy == provider.HoldsCredits || spilled
			if w.Holds == nil && !paidOtherwise && w.HoldsWhy != provider.HoldsLow && w.HoldsWhy != provider.HoldsNoneRouted {
				continue
			}
			_, end, ok := w.Bounds(at)
			if !ok {
				continue
			}
			k := carryKey(q.Provider, q.User, w.LineName())
			c, had := m[k]
			if paidOtherwise {
				if l := c.Left; had && l != nil && sameWindow(w, end, l.End) {
					h := l.Holds
					asOf := l.At
					h.PrevAt, h.AsOf = nil, &asOf
					set(i, j, h)
				}
				continue
			}
			if w.Holds != nil {
				h := *w.Holds
				changed := false
				if !had || c.End != end || !sameFigure(c.Holds, h) {
					c.Holds, c.End, c.At, changed = h, end, at, true
				}
				// a figure with some of the window left counts the window's
				// calls alone
				if w.Used < 100 && (c.Left == nil || c.Left.End != end || !sameFigure(c.Left.Holds, h)) {
					c.Left, changed = &keptFigure{Holds: h, End: end, At: at}, true
				}
				if changed {
					m[k], carry.dirty = c, true
				}
				continue
			}
			// one of an earlier window: the end moved by more than a
			// jitter in the vendor's clock
			if !had || end.Sub(c.End) <= max(time.Minute, windowGap(w)/2) {
				continue
			}
			h := c.Holds
			prev := c.At
			h.PrevAt = &prev
			set(i, j, h)
		}
	}
	carrySave(now)
	return out
}

// windowGap is how long w runs, from its span or name.
func windowGap(w provider.QuotaWindow) time.Duration {
	if w.Span > 0 {
		return w.Span
	}
	start, end, ok := w.Bounds(time.Time{})
	if !ok {
		return 0
	}
	return end.Sub(start)
}
