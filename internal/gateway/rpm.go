package gateway

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A provider's MaxRPM (coeo91 on Discord: OpenRouter's free models take 20
// requests a minute, which a limit at once of 1 doesn't keep to) is how
// many requests each of its keys or accounts — a candidate's who(), as for
// MaxConcurrency — sends the vendor in any 60 seconds. Every request that
// goes out counts: each try of the forward loop (a retry, the next key or
// account, a fallback), each request a try makes on the way (a second ask
// after the vendor refused a beta or a shape), and the gateway's own asks
// of the provider (count_tokens, System One's decisions, embeddings,
// drawing, video and search). One more waits until the oldest of the
// minute is a minute old: in the order they came, and never longer than
// rpmWait (2 minutes, or the provider's QueueWait when that is shorter).
// One that would wait longer is turned away at once with a 429 whose
// Retry-After is when it could go; one whose agent goes away while it
// waits gives its place back and is never sent.
//
// A try waits for room in the minute after it has its slot at once
// (concurrency.go), right before it is sent, so the time the minute counts
// is when it really goes. Like a full lane, a key or account with no room
// in the minute gives way to another of its provider's, or of its routing
// group, that has room now (laneMate), unless the group waits for a full
// member (Group.WaitFull): then only another of its provider's.
//
// The count is kept as each request's time to go, past and to come: room
// is there when fewer than the limit fall in the last minute, and else the
// next goes a minute after the limit-th from the end. Times only grow, so
// the list stays in order; one taken back (its agent gone) only leaves
// more room. Nothing waits while holding rpms.mu.
//
// WindowRequests in WindowMinutes (CryptoSarom on X) is a second limit of
// the same requests over a longer window, minutes to days: request_window.go.
// Both count in one list, and a request goes when both have room.

// rpmWindow is the rolling window MaxRPM counts over; tests shorten it.
var rpmWindow = time.Minute

// rpmSlack is added to the window. A request is counted when it starts to
// go, but the vendor counts it when it arrives: the first on a connection
// arrives later than the next ones by its dial and TLS handshake, so with
// the bare window the vendor could see one more than the limit in its own
// minute (TestMaxRPMWaitsForRoomInTheMinute went red under CI load, and
// does every time when the first is held 150ms on its way).
var rpmSlack = time.Second

// rpmSpan is how long a request counted stays counted.
func rpmSpan() time.Duration { return rpmWindow + rpmSlack }

// rpmLongest is the longest a request waits for room in the minute when
// the provider's QueueWait isn't shorter; tests shorten it.
var rpmLongest = 2 * time.Minute

// rpmNow is the clock the minute is read on, and rpmTimer the timer a
// request waits for room on; tests hold both, so what they check doesn't
// rest on how fast a loaded machine gets to it (#1791).
var (
	rpmNow   = time.Now
	rpmTimer = func(d time.Duration) (<-chan time.Time, func() bool) {
		t := time.NewTimer(d)
		return t.C, t.Stop
	}
)

// reqLimits are the limits a key's or account's requests are counted
// against: minute a minute (MaxRPM), and window in any stretch of per
// (WindowRequests in WindowMinutes); 0 is none.
type reqLimits struct {
	minute int
	window int
	per    time.Duration
}

// limitsOf is what p holds each of its keys or accounts to.
func limitsOf(p *provider.Provider) reqLimits {
	l := reqLimits{minute: p.RPMLimit()}
	l.window, l.per = p.WindowLimit()
	return l
}

// any says whether there is a limit to count for.
func (l reqLimits) any() bool { return l.minute > 0 || l.window > 0 }

// span is how long a request counted against l stays counted.
func (l reqLimits) span() time.Duration {
	if l.window > 0 {
		return max(l.per+rpmSlack, rpmSpan())
	}
	return rpmSpan()
}

// room is when a request at now could go by l, ts the requests counted, in
// order: now, or once the one that has to leave its minute or its window
// first has left it; long says the window is the one it waits for.
func (l reqLimits) room(ts []time.Time, now time.Time) (at time.Time, long bool) {
	at = now
	if l.minute > 0 && len(ts) >= l.minute {
		if t := ts[len(ts)-l.minute].Add(rpmSpan()); t.After(at) {
			at = t
		}
	}
	if l.window > 0 && len(ts) >= l.window {
		if t := ts[len(ts)-l.window].Add(l.per + rpmSlack); t.After(at) {
			at, long = t, true
		}
	}
	return at, long
}

// now is the clock l is counted on. A window is counted on the wall clock:
// the one a time.Time carries beside it stands still while a Mac sleeps,
// and a lid closed for the night would add the night to the window.
func (l reqLimits) now() time.Time {
	if l.window > 0 {
		return rpmNow().Round(0)
	}
	return rpmNow()
}

// rpms are the times of the requests of each key or account with a MaxRPM
// or a window of requests.
type rpms struct {
	mu sync.Mutex
	m  map[string][]time.Time
	// win is the window each one in m is counted over, none for a MaxRPM
	// alone; file is where those are kept (request_window.go)
	win  map[string]reqLimits
	file windowFile
}

// errRPM turns a request away that would wait longer than it may for room
// in the minute, or in the window of per (0: the minute): after is how long
// until it could go.
type errRPM struct {
	limit int
	per   time.Duration
	after time.Duration
	wait  time.Duration
}

func (e *errRPM) Error() string {
	if e.per > 0 {
		return fmt.Sprintf("%d requests in %s is its limit, and the next could go in %s", e.limit, provider.MinutesInWords(int(e.per/time.Minute)), spanSaid(max(e.after-rpmSlack, time.Second)))
	}
	return fmt.Sprintf("%d requests a minute is its limit, and the next could go in %.0fs, longer than a request waits (%.0fs)", e.limit, math.Ceil(e.after.Seconds()), e.wait.Seconds())
}

// retryAfter is e's Retry-After, in whole seconds, at least 1.
func (e *errRPM) retryAfter() string {
	return fmt.Sprint(max(int(math.Ceil(e.after.Seconds())), 1))
}

// rpmWait is how long a request to p waits for room in the minute at most.
func rpmWait(p provider.Provider) time.Duration {
	if w := time.Duration(p.QueueWait) * time.Second; w > 0 && w < rpmLongest {
		return w
	}
	return rpmLongest
}

// prune drops who's times that lim no longer counts at now: a minute (and
// rpmSlack) old or older, or with a window as old as that. With a window,
// one further ahead than a request waits is let go too: the clock was set
// back since, and it would count for that much longer.
func (l *rpms) prune(who string, lim reqLimits, now time.Time) []time.Time {
	ts := l.m[who]
	i := 0
	for i < len(ts) && !ts[i].After(now.Add(-lim.span())) {
		i++
	}
	ts = ts[i:]
	if lim.window > 0 {
		for len(ts) > 0 && ts[len(ts)-1].Sub(now) > windowAhead {
			ts = ts[:len(ts)-1]
		}
	}
	if len(ts) == 0 {
		delete(l.m, who)
		return nil
	}
	l.m[who] = ts
	return ts
}

// reserve takes who's next time to go, at most longest from now: now when
// lim has room, else once it has. With longest 0, for a request a try under
// way makes, there is no bound, and only the minute is waited for: a window
// counts it, but holds back no try it let begin, which could wait hours.
func (l *rpms) reserve(who string, lim reqLimits, longest time.Duration, now time.Time) (time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m, l.win = map[string][]time.Time{}, map[string]reqLimits{}
	}
	ts := l.prune(who, lim, now)
	waits := lim
	if longest <= 0 {
		waits.window = 0
	}
	at, long := waits.room(ts, now)
	if d := at.Sub(now); longest > 0 && d > longest {
		return time.Time{}, l.full(who, lim, ts, long, d, longest, now)
	}
	// in its place: one that waits for the window goes after one a try
	// under way makes meanwhile
	i := len(ts)
	for i > 0 && ts[i-1].After(at) {
		i--
	}
	l.m[who] = slices.Insert(ts, i, at)
	l.counted(who, lim, now)
	return at, nil
}

// full is why a request for who is turned away: d from now is when it could
// go, by lim's window when long, else by its minute.
func (l *rpms) full(who string, lim reqLimits, ts []time.Time, long bool, d, longest time.Duration, now time.Time) error {
	if !long {
		return &errRPM{limit: lim.minute, after: d, wait: longest}
	}
	noteWindow(who, lim, ts, true, now)
	return &errRPM{limit: lim.window, per: lim.per, after: d, wait: longest}
}

// giveBack takes back a time to go that wasn't used, its agent gone.
func (l *rpms) giveBack(who string, lim reqLimits, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ts := l.m[who]
	for i := len(ts) - 1; i >= 0; i-- {
		if ts[i].Equal(at) {
			l.m[who] = append(ts[:i:i], ts[i+1:]...)
			break
		}
	}
	l.counted(who, lim, lim.now())
	if len(l.m[who]) == 0 {
		delete(l.m, who)
	}
}

// wait waits for room in who's minute and window and counts the request in
// them. It answers how long it waited, and an *errRPM, with nothing counted,
// when the wait would be longer than longest, or ctx's error when ctx ended
// first, its time given back. No limit counts nothing.
func (l *rpms) wait(ctx context.Context, who string, lim reqLimits, longest time.Duration) (time.Duration, error) {
	if !lim.any() {
		return 0, nil
	}
	now := lim.now()
	at, err := l.reserve(who, lim, longest, now)
	if err != nil {
		return 0, err
	}
	d := at.Sub(now)
	if d <= 0 {
		return 0, nil
	}
	defer notePhase(ctx, "rpm")()
	c, stop := rpmTimer(d)
	defer stop()
	select {
	case <-c:
		return d, nil
	case <-ctx.Done():
		// the wait ends before its place is given back, so once the place
		// is back nothing is left to send it
		stop()
		l.giveBack(who, lim, at)
		return lim.now().Sub(now), ctx.Err()
	}
}

// free says whether a request for who would go at once: no limit, or room
// in its minute and its window.
func (l *rpms) free(who string, lim reqLimits) bool {
	if !lim.any() {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		return true
	}
	now := lim.now()
	at, _ := lim.room(l.prune(who, lim, now), now)
	return !at.After(now)
}

// used is how many requests of who's are counted in its minute now, to go
// or gone.
func (l *rpms) used(who string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, since := 0, rpmNow().Add(-rpmSpan())
	for _, t := range l.m[who] {
		if t.After(since) {
			n++
		}
	}
	return n
}

// rpmTicket, on a request's context, counts each request made with it
// against who's limits as it goes out (rpmTransport), waiting at most
// longest (0: as long as the minute takes, reserve). paid is a place the forward loop took already,
// which the first request uses; try marks the forward loop's ticket for
// provider id's try.
type rpmTicket struct {
	l       *rpms
	id      string
	try     bool
	who     string
	lim     reqLimits
	longest time.Duration
	paid    atomic.Bool
}

type rpmKey struct{}

// meterWho is p's key or account as its limits count it: candidate.who for a
// provider not planned as a candidate.
func meterWho(p provider.Provider) string {
	switch {
	case p.Account != nil && p.Account.User != "":
		return (&candidate{p: p}).restKey()
	case p.Account == nil && p.Key != "":
		return (&candidate{p: p}).who()
	}
	return p.ID
}

// metered is ctx with requests made with it counted against p's limits
// (limitsOf) for who, "" for p's own key or account. One counted for who already is
// kept, and so is the forward loop's for a try of p: a try's own requests
// are counted against the key or account the try is of.
func (s *Server) metered(ctx context.Context, p provider.Provider, who string) context.Context {
	lim := limitsOf(&p)
	if !lim.any() {
		return ctx
	}
	if who == "" {
		who = meterWho(p)
	}
	if t, ok := ctx.Value(rpmKey{}).(*rpmTicket); ok && (t.who == who || t.try && t.id == p.ID) {
		return ctx
	}
	return context.WithValue(ctx, rpmKey{}, &rpmTicket{l: &s.rpms, who: who, lim: lim, longest: rpmWait(p)})
}

// paidFor is ctx whose first request to who is counted already: the
// forward loop waited for it. The ones the try makes after it (a second
// ask after the vendor refused a beta or a shape) wait as long as it
// takes: the try is under way, and turned away it would rest its key or
// account for nothing. That is never long, the minute's places to come
// being bounded by rpmWait; the window counts them without a wait (reserve).
func (s *Server) paidFor(ctx context.Context, p provider.Provider, who string) context.Context {
	t := &rpmTicket{l: &s.rpms, id: p.ID, try: true, who: who, lim: limitsOf(&p)}
	t.paid.Store(true)
	return context.WithValue(ctx, rpmKey{}, t)
}

// rpmTransport counts each request whose context has a ticket against its
// limits before it goes out, waiting for room in the minute and the window.
type rpmTransport struct{ next http.RoundTripper }

func (t rpmTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if tk, ok := r.Context().Value(rpmKey{}).(*rpmTicket); ok && !tk.paid.CompareAndSwap(true, false) {
		if _, err := tk.l.wait(r.Context(), tk.who, tk.lim, tk.longest); err != nil {
			if r.Body != nil {
				r.Body.Close()
			}
			var e *errRPM
			if errors.As(err, &e) {
				return nil, fmt.Errorf("%s: %w", provider.RestShown(tk.who), err)
			}
			return nil, err
		}
	}
	// its headers, both ways, for the call it is for (wire_headers.go)
	done := upstreamBegins(r, "")
	res, err := t.next.RoundTrip(r)
	done(res, err)
	return res, err
}
