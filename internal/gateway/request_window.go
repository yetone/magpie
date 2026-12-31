package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
)

// A provider's window of requests (Provider.WindowRequests in
// WindowMinutes) is how many requests each of its keys or accounts is sent
// in any stretch of minutes, hours or days (CryptoSarom on X: "when an
// account has sent more than its number of requests, switch to the next").
// The requests are counted as MaxRPM counts them (rpm.go), in the same
// list. What differs is what a full one does: a minute has room again
// while a request waits for it, a window of hours doesn't. So one with no
// room within the time a request waits is passed over at once for the next
// key, account or member (windowShut), and only when every one is does the
// agent get a 429, with when the first of them has room.
//
// Nobody failed: no rest is given, and nothing is held against the account.
//
// The counts are kept in a file, as a magpie updated in the third hour of
// a window of five would send all of it again.

// windowAhead is how far ahead of now a request counted may be: one
// waiting for room is counted at the time it goes, at most rpmLongest
// ahead. One further ahead is from before the clock was set back.
const windowAhead = 10 * time.Minute

// windowOut is a key or account whose window filled up: routing puts it
// after the ones that have room (restLast) until back, when a quarter of
// its window is free, not the moment one request is: it would be sent one
// request, be full again, and have every conversation moved to it and away
// again at each.
type windowOut struct {
	lim  reqLimits
	back time.Time
}

// windowsOut are those, by candidate.who. As the rests are, for the whole
// process: what orders the candidates has no Server. n is how many there
// are, for a request to read when nobody has a window.
var windowsOut struct {
	n  atomic.Int32
	mu sync.RWMutex
	m  map[string]windowOut
}

// noteWindow keeps who among windowsOut, or lets it go, by the requests
// counted against lim's window at now, in order. out says it is among them
// already (a file's word for it).
func noteWindow(who string, lim reqLimits, ts []time.Time, out bool, now time.Time) {
	full := len(ts) >= lim.window
	if !full && !out && windowsOut.n.Load() == 0 {
		return
	}
	windowsOut.mu.Lock()
	defer windowsOut.mu.Unlock()
	was, ok := windowsOut.m[who]
	out = out || ok && was.lim.window == lim.window && was.lim.per == lim.per && was.back.After(now)
	// those that have to leave the window for a quarter of it to be free
	leave := len(ts) - (lim.window - max(1, lim.window/4))
	if !full && !out || leave <= 0 {
		delete(windowsOut.m, who)
	} else {
		if windowsOut.m == nil {
			windowsOut.m = map[string]windowOut{}
		}
		windowsOut.m[who] = windowOut{lim, ts[leave-1].Add(lim.per + rpmSlack)}
	}
	windowsOut.n.Store(int32(len(windowsOut.m)))
}

// windowSpent is, for c among windowsOut now, its window and when it is
// back to its place; ok is false for any other.
func (c *candidate) windowSpent(now time.Time) (w windowOut, ok bool) {
	if windowsOut.n.Load() == 0 {
		return windowOut{}, false
	}
	n, per := c.p.WindowLimit()
	if n <= 0 {
		return windowOut{}, false
	}
	windowsOut.mu.RLock()
	w, ok = windowsOut.m[c.who()]
	windowsOut.mu.RUnlock()
	if !ok || w.lim.window != n || w.lim.per != per || !w.back.After(now) || w.back.Sub(now) > per+windowAhead {
		return windowOut{}, false
	}
	return w, true
}

// takesNow says c neither rests nor has its window used up: Dynamic, which
// orders a group again after restLast, puts one that does behind.
func (c *candidate) takesNow() bool {
	if _, resting := c.resting(); resting {
		return false
	}
	_, spent := c.windowSpent(rpmNow().Round(0))
	return !spent
}

// windowUsed marks w, c's row, with its window when that is used up, and
// says whether it is.
func (w *Weighed) windowUsed(c *candidate, now time.Time) bool {
	out, ok := c.windowSpent(now)
	if !ok {
		return false
	}
	w.WindowFull, w.WindowMinutes, w.WindowFree = out.lim.window, int(out.lim.per/time.Minute), &out.back
	return true
}

// fresh says a row is one a conversation may be moved to for its place in
// the order: neither resting nor with its window used up.
func (w *Weighed) fresh() bool { return w.Rest == nil && w.WindowFull == 0 }

// windowBehind says whether order[i]'s window is used up while one with
// room leads: restLast put it behind that one, and neither a conversation
// kept, nor one spread, nor a turn brings it forward again.
func windowBehind(order []Weighed, i int) bool {
	return i > 0 && i < len(order) && order[i].WindowFull > 0 && order[0].WindowFull == 0
}

// shut is why no request for who goes now nor within longest: its window
// has no room by then. nil when it has, or there is no window. The minute
// isn't looked at: a request waits for that one in its turn.
func (l *rpms) shut(who string, lim reqLimits, longest time.Duration) *errRPM {
	if lim.window <= 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		return nil
	}
	now := lim.now()
	ts := l.prune(who, lim, now)
	at, _ := reqLimits{window: lim.window, per: lim.per}.room(ts, now)
	d := at.Sub(now)
	if d <= longest {
		return nil
	}
	return l.full(who, lim, ts, true, d, longest, now).(*errRPM)
}

// windowShut is shut of c.
func (s *Server) windowShut(c *candidate) *errRPM {
	if n, _ := c.p.WindowLimit(); n <= 0 {
		return nil
	}
	return s.rpms.shut(c.who(), limitsOf(&c.p), rpmWait(c.p))
}

// ofWindow is err as a window's that is used up, nil for any other, a
// minute's among them.
func ofWindow(err error) *errRPM {
	if e := (*errRPM)(nil); errors.As(err, &e) && e.per > 0 {
		return e
	}
	return nil
}

// windowTold is code and err for a side route's answer (an embedding, an
// image, a vendor's own API) that p's vendor never saw: 429 with a
// Retry-After when err is a window's of p that is used up, magpie's own limit
// and no failure of the vendor's, as writeForwardError has a chat's.
func windowTold(h http.Header, p provider.Provider, code int, err error) (int, error) {
	e := ofWindow(err)
	if e == nil {
		return code, err
	}
	h.Set("Retry-After", e.retryAfter())
	return http.StatusTooManyRequests, fmt.Errorf("%s: %w", p.Name, e)
}

// shutWindow is a candidate passed over for its window, by its label, and
// when that has room.
type shutWindow struct {
	label string
	err   errRPM
	at    time.Time
}

// soonerWindow is the one of was and c, turned away by e, whose window has
// room first: the agent is told of that one when nobody has any.
func soonerWindow(was *shutWindow, c *candidate, e *errRPM) *shutWindow {
	at := time.Now().Add(e.after)
	if was != nil && !at.Before(was.at) {
		return was
	}
	return &shutWindow{c.label(), *e, at}
}

// said is what the agent is told, as laneMessage says it, and the
// Retry-After beside it, by the time it is told.
func (w *shutWindow) said() (msg, after string) {
	e := w.err
	e.after = max(time.Until(w.at), time.Second)
	return fmt.Sprintf("%s: %s; try again then", w.label, e.Error()), e.retryAfter()
}

// allHeld says that each of cs rests until a time its vendor told, or in a
// way serve answers without asking: with only those behind it, one whose
// window is used up is the last there is to ask, and the agent is told of
// its window.
func allHeld(cs []candidate) bool {
	_, _, spent := quotaHeld(cs)
	_, _, timed := timedHeld(cs)
	_, _, over := overloadHeld(cs)
	_, _, unserved := unservedHeld(cs)
	return spent || timed || over || unserved
}

// saidWindowFull is a route's order with c's rows marked passed over for
// their window (saidSessionsFull). They say when it is back to its place,
// as a row restLast marked does.
func saidWindowFull(order []Weighed, c *candidate) []Weighed {
	order = slices.Clone(order)
	now := rpmNow().Round(0)
	for i := range order {
		if order[i].ID == c.rest && order[i].Model == c.model {
			order[i].windowUsed(c, now)
		}
	}
	return order
}

// spanSaid is a wait in words, rounded up: "45 seconds", "12 minutes", "3
// hours 12 minutes", "2 days 5 hours".
func spanSaid(d time.Duration) string {
	some := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	both := func(n int, unit string, m int, of string) string {
		if m == 0 {
			return some(n, unit)
		}
		return some(n, unit) + " " + some(m, of)
	}
	up := func(unit time.Duration) int { return max(int((d+unit-1)/unit), 1) }
	if d <= 2*time.Minute {
		return some(up(time.Second), "second")
	}
	m := up(time.Minute)
	switch {
	case m < 60:
		return some(m, "minute")
	case m < 24*60:
		return both(m/60, "hour", m%60, "minute")
	}
	h := up(time.Hour)
	return both(h/24, "day", h%24, "hour")
}

// windowFile is where an rpms' windows are kept, under its mu.
type windowFile struct {
	path    string // "": nowhere (any Server but the one that listens)
	pending bool   // a write is waiting
	off     bool   // written no more (letGo)
	broken  bool   // the file there couldn't be read: it is put aside before a write
	size    int    // of the last write
	writing *sync.Mutex
}

// windowsPath is the file of the windows' counts, beside the rests'.
func windowsPath() string {
	return filepath.Join(filepath.Dir(provider.Path()), "request-windows.json")
}

// A count waits windowsFlushAfter for the file to be written, with what is
// counted meanwhile, and a large file windowsFlushLarge, as a busy gateway
// has a write waiting always (sticksWindow). A crash loses the last of it.
const (
	windowsFlushAfter = 5 * time.Second
	windowsFlushLarge = time.Minute
	windowsLarge      = 64 << 10
)

// savedWindow is a key's or account's requests in its window as the file
// has them: Sent are the seconds from the one before to each, the first
// from From (Unix), each rounded up. The window is kept with them for the
// file to be read without the providers.
type savedWindow struct {
	Requests int     `json:"requests"`
	Minutes  int     `json:"minutes"`
	From     int64   `json:"from"`
	Sent     []int64 `json:"sent"`
	Out      bool    `json:"out,omitempty"` // among windowsOut
}

// windowsKept are the rpms with a file, for FlushSticks.
var windowsKept struct {
	sync.Mutex
	m map[*rpms]bool
}

// flushWindows writes what the windows have waiting.
func flushWindows() {
	windowsKept.Lock()
	all := slices.Collect(maps.Keys(windowsKept.m))
	windowsKept.Unlock()
	for _, l := range all {
		l.saveWindows()
	}
}

// keepAt reads the windows' counts at path, and keeps them there from now
// on. A file that can't be read is unknown: the counts start empty, and it
// is put aside, never written over.
func (l *rpms) keepAt(path string) {
	saved, err := readWindows(path)
	if err != nil {
		log.Printf("gateway: the requests counted in each window could not be read, and are counted from none: %v", err)
	}
	now := rpmNow().Round(0)
	l.mu.Lock()
	if l.m == nil {
		l.m, l.win = map[string][]time.Time{}, map[string]reqLimits{}
	}
	l.file = windowFile{path: path, broken: err != nil, writing: &sync.Mutex{}}
	for who, w := range saved {
		if _, counted := l.m[who]; counted || who == "" ||
			w.Requests < 1 || w.Requests > provider.MaxWindowRequests || w.Minutes < 1 || w.Minutes > provider.MaxWindowMinutes {
			continue
		}
		lim := reqLimits{window: w.Requests, per: time.Duration(w.Minutes) * time.Minute}
		var ts []time.Time
		at := w.From
		for _, d := range w.Sent {
			at += d
			// a second ahead is the rounding; more is a clock set back since
			if t := time.Unix(at, 0); !t.After(now.Add(time.Second)) && t.After(now.Add(-lim.span())) {
				ts = append(ts, t)
			}
		}
		if len(ts) == 0 {
			continue
		}
		slices.SortFunc(ts, time.Time.Compare)
		l.m[who], l.win[who] = ts, lim
		noteWindow(who, lim, ts, w.Out, now)
	}
	l.mu.Unlock()
	windowsKept.Lock()
	if windowsKept.m == nil {
		windowsKept.m = map[*rpms]bool{}
	}
	windowsKept.m[l] = true
	windowsKept.Unlock()
}

// readWindows is the file at path, nothing when there is none.
func readWindows(path string) (map[string]savedWindow, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var saved map[string]savedWindow
	if err := json.Unmarshal(b, &saved); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return saved, nil
}

// letGo has the counts written no more: the magpie the port was handed to
// keeps them from here, or the gateway ended.
func (l *rpms) letGo() {
	l.mu.Lock()
	l.file.off = true
	l.mu.Unlock()
	windowsKept.Lock()
	delete(windowsKept.m, l)
	windowsKept.Unlock()
}

// counted is called under l.mu with who's requests changed: whether its
// window is used up is seen to, and the file is written in a while.
func (l *rpms) counted(who string, lim reqLimits, now time.Time) {
	if lim.window <= 0 {
		if _, had := l.win[who]; !had {
			return
		}
		delete(l.win, who) // its window was taken off
	} else {
		l.win[who] = lim
		noteWindow(who, lim, l.m[who], false, now)
	}
	if l.file.path == "" || l.file.pending || l.file.off {
		return
	}
	l.file.pending = true
	after := windowsFlushAfter
	if l.file.size > windowsLarge {
		after = windowsFlushLarge
	}
	time.AfterFunc(after, func() {
		defer contained("the saving of the requests counted in each window")
		l.saveWindows()
	})
}

// saveWindows writes the windows' counts, if a write is waiting. The file
// is made and written with l.mu let go: a request counts meanwhile.
func (l *rpms) saveWindows() {
	l.mu.Lock()
	writing := l.file.writing
	l.mu.Unlock()
	if writing == nil {
		return
	}
	writing.Lock()
	defer writing.Unlock()
	now := rpmNow().Round(0)
	type counts struct {
		lim reqLimits
		ts  []time.Time
	}
	all := map[string]counts{}
	l.mu.Lock()
	path, broken := l.file.path, l.file.broken
	if !l.file.pending || l.file.off {
		l.mu.Unlock()
		return
	}
	l.file.pending = false
	for who, lim := range l.win {
		ts := l.prune(who, lim, now)
		if len(ts) == 0 {
			delete(l.win, who)
			noteWindow(who, lim, nil, false, now)
			continue
		}
		all[who] = counts{lim, slices.Clone(ts)}
	}
	l.mu.Unlock()
	saved := make(map[string]savedWindow, len(all))
	for who, c := range all {
		saved[who] = savedAs(who, c.lim, c.ts, now)
	}
	b, err := json.Marshal(saved)
	if err != nil {
		return
	}
	if err := writeWindows(path, b, broken); err != nil {
		log.Printf("gateway: the requests counted in each window could not be saved: %v", err)
		return
	}
	l.mu.Lock()
	l.file.size, l.file.broken = len(b), false
	l.mu.Unlock()
}

// savedAs is who's requests for the file.
func savedAs(who string, lim reqLimits, ts []time.Time, now time.Time) savedWindow {
	w := savedWindow{Requests: lim.window, Minutes: int(lim.per / time.Minute), Sent: make([]int64, len(ts))}
	last := int64(0)
	for i, t := range ts {
		at := t.Unix()
		if t.Nanosecond() > 0 {
			at++
		}
		if i == 0 {
			w.From, last = at, at
		}
		w.Sent[i], last = at-last, at
	}
	windowsOut.mu.RLock()
	out, ok := windowsOut.m[who]
	windowsOut.mu.RUnlock()
	w.Out = ok && out.lim.window == lim.window && out.lim.per == lim.per && out.back.After(now)
	return w
}

// writeWindows writes b at path through a file renamed over it; one there
// that couldn't be read is moved aside first, to <path>.bad.
func writeWindows(path string, b []byte, broken bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	target, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return err
	}
	if broken {
		if err := os.Rename(target, target+".bad"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	tmp := target + ".magpie-tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := steady.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
