package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/provider"
)

// An agent's request that magpie holds before routing it went nowhere a
// user could see (heyusaku6 on X): Codex thought for over ten minutes on a
// routing group's model, then on two others, the Routing page showed none
// of them, and only a restart of Codex and magpie ended it. Codex waits for
// a reply's headers with no limit of its own, and a request shows on the
// Routing page once a route is begun for it, so whatever held it before
// that (a lock, a wait with no end) held it in silence.
//
// What held it isn't known. So a request with no route begun for it is
// shown on the Routing page as routing once it has waited unroutedShow,
// and is answered with an error once it has waited unroutedMost, with
// magpie's log saying where every goroutine stood. Its context ends then
// too, so what waits on it lets go.
//
// Two minutes of a spinner before that error was a torment of its own
// (sharwowwow on X). Most of what comes before a route is a wait magpie
// knows of and that may rightly be long: the body still arriving (an
// image over a slow link), masking (the local model), the routing
// group's decision model, an image described for a model that can't see,
// a Codex reset spent, the plugins' gateway hooks and JS middleware, a
// slot or a minute's room (noteWait, notePhase). The rest is magpie's own
// work: parsing, the catalog, the plan. A request that has spent
// unroutedUnknown in none of those waits, added up however they came, is
// answered then with the same error; one in those waits still has
// unroutedMost. 30s is three times the slowest such work a report has
// measured (a cold catalog sync, ~8.5s) and leaves a loaded machine room.
//
// Masking's time, its wait for the local model's turn with it, counts
// toward neither (noteMasking). The model is slow but bounded: each piece
// of text it reads has classifyTimeout, a load gpuLoadTimeout or
// loadTimeout, and one that fails holds requests back at once
// (internal/pii). A 480 KB request on an RX 470/580 took 90s of the
// model's work, more on its CPU, and was answered 504 at 2 minutes, its
// work thrown away, however often it was sent again (#3682). What isn't
// masking still has unroutedMost, with bounded upload credit below, so
// a hook or a describe that hangs after masking is still answered.
var unroutedShow, unroutedUnknown, unroutedMost = 15 * time.Second, 30 * time.Second, 2 * time.Minute

// Uploads earn time at 32 KiB/s, only for time actually spent reading
// wire bytes. A large conversation over a slow link can finish (#4775),
// while a trickle still runs out of the ordinary two-minute hold. The
// socket's idle deadline and the decoded body size limit also still hold.
// Even compressed input that produces no decoded bytes can earn no more
// than eight minutes, bounding a non-masking hold to ten minutes overall.
// The grace is a var only for tests, which scale it with unroutedMost; it
// is counted in whole seconds.
const unroutedUploadRate = 32 << 10

var unroutedUploadGrace = 8 * time.Minute

// Time magpie stood still is not time it held a request. The process can
// be given no CPU at all: the computer asleep or hibernating with the
// request half done, a laptop's lid closed, Windows suspending the app,
// or paging and other programs starving it. Go's clock on Windows counts
// sleep and hibernation as time gone by (the interrupt time), so on
// resume such a request is found held past unroutedUnknown in no wait
// magpie knows of and answered 504, though magpie did nothing in that
// time (connor_yang on Discord: held 1m12s, 0.3s of it in known waits,
// its 30s timer run 42s late, every goroutine standing where the
// resumed process found it). Nothing runs while the process stands
// still, timers included, so a timer that fires past its time by more
// than unroutedLate measures it: unknown's and most's timers are set for
// at most unroutedStep at a time, and the time each ran late is left
// out of the hold they judge (ustood, mstood), at most a step short of
// the whole of it. A hold that stands on magpie's own work fires its
// timers on time and is answered as before.
const unroutedLate = time.Second

// unroutedStep is the longest unknown's and most's timers are set for at
// once: five seconds, or a sixth of the limit a test makes shorter.
func unroutedStep(limit time.Duration) time.Duration { return min(5*time.Second, limit/6) }

// unroutedAfter is time.AfterFunc for unknown's and most's timers; a test
// fires them late, as a process that stood still does.
var unroutedAfter = time.AfterFunc

// stoodStill is how long magpie stood still before a timer due at due
// fired at now: how late it fired, when that is past unroutedLate, and
// only up to since when a wait that already leaves its time out began
// then (in).
func stoodStill(now, due time.Time, in bool, since time.Time) time.Duration {
	if due.IsZero() {
		return 0
	}
	if in && since.Before(now) {
		now = since
	}
	if late := now.Sub(due); late > unroutedLate {
		return late
	}
	return 0
}

// unroutedWatched is whether a request to path is an agent's turn, which
// is given a route once magpie knows where it goes: Chat, Responses,
// Messages, Gemini (Interactions too) and Codex's own backend. A compaction or a model list
// has no route of its own, and an MCP or a search call is not a turn.
func unroutedWatched(path string) bool {
	switch path {
	case "/v1/chat/completions", "/chat/completions", "/v1/responses", "/responses",
		"/v1/messages", "/messages", CodexPath + "/responses", interactionsPath, interactionsQuotaPath:
		return true
	}
	return strings.HasPrefix(path, "/v1beta/models/") && (strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent"))
}

// unroutedProto is the API path's client speaks, for its error.
func unroutedProto(path string) provider.Protocol {
	switch {
	case strings.HasSuffix(path, "/messages"):
		return provider.Anthropic
	case strings.HasPrefix(path, "/v1beta/"):
		return provider.Gemini
	case strings.HasSuffix(path, "/responses"):
		return provider.Responses
	}
	return provider.Chat
}

// heldAnswered, when set, is called as giveUp has answered a request, its
// client free to read the answer and close: a test holds it there.
// A pointer, as a giveUp of a test's request may run on after it.
var heldAnswered atomic.Pointer[func(u *unroutedHold)]

// errUnrouted ends a request's context when magpie stopped holding it.
var errUnrouted = errors.New("magpie held the request too long before routing it")

// heldWriter is the client's writer while magpie may still answer for its
// handler: what the handler writes goes through it, and once magpie has
// answered (gaveUp) the handler's writes go nowhere. The handler's headers
// are its own until it writes, so magpie's answer never shares a map
// another goroutine is filling.
type heldWriter struct {
	w      http.ResponseWriter
	mu     sync.Mutex
	hdr    http.Header
	wrote  bool // the handler began its reply
	gaveUp bool // magpie answered for it
}

func newHeldWriter(w http.ResponseWriter) *heldWriter {
	return &heldWriter{w: w, hdr: http.Header{}}
}

func (h *heldWriter) Header() http.Header {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.wrote {
		return h.w.Header()
	}
	return h.hdr
}

// begin is the handler's reply starting: its headers go to the client's.
// Called with mu held; false once magpie has answered.
func (h *heldWriter) begin() bool {
	if h.gaveUp {
		return false
	}
	if !h.wrote {
		h.wrote = true
		out := h.w.Header()
		for k, vs := range h.hdr {
			out[k] = vs
		}
	}
	return true
}

func (h *heldWriter) WriteHeader(code int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.begin() {
		h.w.WriteHeader(code)
	}
}

func (h *heldWriter) Write(b []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.begin() {
		return 0, http.ErrHandlerTimeout
	}
	return h.w.Write(b)
}

func (h *heldWriter) Flush() { _ = h.FlushError() }

// FlushError is http.ResponseController's Flush, which looks for it
// before it unwraps.
func (h *heldWriter) FlushError() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.begin() {
		return http.ErrHandlerTimeout
	}
	return http.NewResponseController(h.w).Flush()
}

// Unwrap is for http.ResponseController's deadlines.
func (h *heldWriter) Unwrap() http.ResponseWriter { return h.w }

// claim takes the reply for magpie, unless the handler began one: from
// here the handler's writes go nowhere, and send writes magpie's answer.
// Between the two its route is ended (#4200), so a client that has the
// answer finds the request's route done.
func (h *heldWriter) claim() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.wrote || h.gaveUp {
		return false
	}
	h.gaveUp = true
	return true
}

// send writes magpie's own reply, whole, once claim took it. Its length
// is said, so the client has all of it while the handler may still be
// held: a reply of no length ends only when the handler does.
func (h *heldWriter) send(proto provider.Protocol, status int, msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rec := httptest.NewRecorder()
	writeError(rec, proto, status, msg)
	out := h.w.Header()
	for k, vs := range rec.Header() {
		out[k] = vs
	}
	out.Set("Content-Length", strconv.Itoa(rec.Body.Len()))
	out.Set("Connection", "close")
	h.w.WriteHeader(status)
	h.w.Write(rec.Body.Bytes())
	_ = http.NewResponseController(h.w).Flush()
}

// unroutedHold is one watched request's watch: the route that shows it
// while it waits, and what ends it.
type unroutedHold struct {
	s *Server
	r *http.Request
	f *inflight
	// agent is who it is shown as (callerFrom), read as it comes: the
	// timers never read its headers, which withCaller and decodedBody
	// change meanwhile
	agent  string
	w      *heldWriter
	cancel context.CancelCauseFunc
	asked  atomic.Value // string: the model it asked for, once read
	shown  *Route       // under f.mu
	ended  bool         // under f.mu: answered by magpie
	over   bool         // under f.mu: its handler returned

	// client is who it is shown as from (clientSeenOf), read as it comes
	// as agent is: forwardedFor reads its headers, which decodedBody
	// changes as the body is read (#8560). The caller's key is read with
	// it, so the show timer reads nothing of the request.
	client                 clientSeen
	callerKey, callerKeyAs string
	// from is where its body comes from (bodyFrom), read with client
	from bodyFrom

	// saved is closed once giveUp, having answered, has written its
	// report: a test waits for it before its temp HOME goes
	saved chan struct{}
	// masking counts the maskings under way for it: one held there waits
	// for Settings → Privacy & Security's local model, and its error says so
	masking atomic.Int32
	// the body as it arrives (waitedBody): the bytes read, when the
	// first and the last came (unix nanoseconds), whether a read met its
	// end (or an error), and stopped once magpie answered for it while it
	// was still arriving, so its handler reads no more of it
	bodyRead    atomic.Int64
	bodyFirst   atomic.Int64
	bodyLast    atomic.Int64
	bodyEnded   atomic.Bool
	bodyStopped atomic.Bool

	// the waits magpie knows it is in (noteWait), under wmu: how many are
	// under way, since when one has been, the time spent in one before
	// that, and whether unknown fired in one and looks again at its end
	wmu     sync.Mutex
	waits   int
	since   time.Time
	excused time.Duration
	due     bool
	unknown *time.Timer
	// when unknown's timer is due, and the time magpie stood still that
	// its firings found outside a known wait (stoodStill)
	udue   time.Time
	ustood time.Duration
	// each kind of known wait it was in, in the order first met, for the
	// report of where it was held (heldReport)
	kinds []*waitKind
	// how long plugins' request hooks may take of it, by the time the user
	// gave them (noteHooks): that time counts toward unroutedMost no more
	hookMost time.Duration

	// the same for the maskings under way (noteMasking), whose time
	// counts toward unroutedMost no more: how many, since when, the time
	// spent masking before that, and whether most fired while masking
	mwaits   int
	msince   time.Time
	mexcused time.Duration
	mdue     bool
	most     *time.Timer
	// the same for most's timer, outside a masking
	mdueAt time.Time
	mstood time.Duration
	// gid is its handler's goroutine, whose own stack the report puts
	// first (heldOwn): a report cut short, or pasted in part, still says
	// where the request itself stood (wilsonxuuuu on X: 30s in no wait
	// magpie knew of, the stacks cut from the tweet)
	gid uint64
}

type unroutedKey struct{}

// unroutedOf is ctx's watch while its handler runs, and nil after: the
// context's value reaches it through the watch's held, as its timers do,
// since a stopped context timer (a WithTimeout under the request's) keeps
// its context, and so this value, as a stopped timer of its own would.
func unroutedOf(ctx context.Context) *unroutedHold {
	if held, _ := ctx.Value(unroutedKey{}).(*atomic.Pointer[unroutedHold]); held != nil {
		return held.Load()
	}
	return nil
}

// noteAsked tells ctx's watch the model its request asked for, for the
// route that shows it. A route shown before the model was read (a body
// still arriving past unroutedShow) is given it now, or its Routing row
// would name no model for as long as it waits, and after it is stopped
// (#8668).
func noteAsked(ctx context.Context, model string) {
	u := unroutedOf(ctx)
	if u == nil {
		return
	}
	u.asked.Store(model)
	u.f.mu.Lock()
	defer u.f.mu.Unlock()
	if u.shown != nil {
		u.s.trace.update(u.shown, func(r *Route) {
			if r.Model == "" {
				r.Model = model
			}
		})
	}
}

// noteMasking tells ctx's watch its request is being masked, until the
// func it answers is called: a wait it knows of, whose time counts
// toward neither unroutedUnknown nor unroutedMost.
func noteMasking(ctx context.Context) func() {
	u := unroutedOf(ctx)
	if u == nil {
		return func() {}
	}
	u.masking.Add(1)
	waited := u.wait("masking")
	u.wmu.Lock()
	if u.mwaits == 0 {
		u.msince = time.Now()
	}
	u.mwaits++
	u.wmu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			u.masking.Add(-1)
			waited()
			u.masked()
		})
	}
}

// masked ends a masking: the last to end adds its time to mexcused, and
// if most fired meanwhile it is set for what is left of it.
func (u *unroutedHold) masked() {
	u.wmu.Lock()
	defer u.wmu.Unlock()
	if u.mwaits--; u.mwaits > 0 {
		return
	}
	now := time.Now()
	u.mexcused += now.Sub(u.msince)
	if u.mdue {
		u.mdue = false
		u.armMost(now, max(unroutedMost-u.unmaskedLocked(now), 0))
	}
}

// unmaskedLocked is how long the request has been held other than
// masking, the upload time earned by received bytes and the time its
// plugins' request hooks were given; wmu is held.
func (u *unroutedHold) unmaskedLocked(now time.Time) time.Duration {
	d := now.Sub(u.f.start) - u.mexcused - u.mstood
	if u.mwaits > 0 {
		d -= now.Sub(u.msince)
	}
	for _, k := range u.kinds {
		spent := k.spent
		if k.n > 0 {
			spent += now.Sub(k.since)
		}
		switch k.kind {
		case hooksWait:
			d -= min(spent, u.hookMost)
		case "body":
			// Clamp before multiplying: compressed wire bytes need not
			// be bounded by the decoded size cap, and may overflow time.
			read := min(u.bodyRead.Load(), int64(unroutedUploadGrace/time.Second)*unroutedUploadRate)
			earned := time.Duration(read) * time.Second / unroutedUploadRate
			d -= min(spent, earned)
		}
	}
	return d
}

// checkMost is most's timer: a request held unroutedMost other than
// masking, earned upload time and its hooks' own is answered for; one masking now is
// looked at again when that ends, and one with time left, when that is up,
// but no sooner than unroutedRecheck. While an upload earns at least as
// fast as it is read, its held time stands still, so what is left of it
// doesn't shrink: a sliver left would be looked at again every sliver for
// as long as the body kept coming.
func (u *unroutedHold) checkMost() {
	u.wmu.Lock()
	now := time.Now()
	u.mstood += stoodStill(now, u.mdueAt, u.mwaits > 0, u.msince)
	u.mdueAt = time.Time{}
	if u.mwaits > 0 {
		u.mdue = true
		u.wmu.Unlock()
		return
	}
	if left := unroutedMost - u.unmaskedLocked(now); left > 0 {
		u.armMost(now, max(left, unroutedRecheck()))
		u.wmu.Unlock()
		return
	}
	u.wmu.Unlock()
	u.giveUp(false)
}

// unroutedRecheck is the least checkMost waits before it looks again: a
// second, or an eighth of unroutedMost when a test makes that shorter. A
// hold is answered at most that late.
func unroutedRecheck() time.Duration { return min(time.Second, unroutedMost/8) }

// armMost sets most's timer for d from now, at most a step; wmu is held.
func (u *unroutedHold) armMost(now time.Time, d time.Duration) {
	d = min(d, unroutedStep(unroutedMost))
	u.mdueAt = now.Add(d)
	u.most.Reset(d)
}

// armUnknown sets unknown's timer for d from now, at most a step; wmu is
// held.
func (u *unroutedHold) armUnknown(now time.Time, d time.Duration) {
	d = min(d, unroutedStep(unroutedUnknown))
	u.udue = now.Add(d)
	u.unknown.Reset(d)
}

// stood is how long magpie stood still while it held the request, as
// its timers found it (stoodStill).
func (u *unroutedHold) stood() time.Duration {
	u.wmu.Lock()
	defer u.wmu.Unlock()
	return max(u.ustood, u.mstood)
}

// noteWait tells ctx's watch its request is in a wait magpie knows of
// until the func it answers is called: the time it spends there counts
// toward unroutedMost alone, not unroutedUnknown.
// kind names the wait in the report of a request held too long
// (heldReport): "body", "body room", "hooks" and the rest.
func noteWait(ctx context.Context, kind string) (done func()) {
	u := unroutedOf(ctx)
	if u == nil {
		return func() {}
	}
	return u.wait(kind)
}

// hooksWait is the kind of the wait for plugins' request hooks.
const hooksWait = "plugin hooks"

// noteHooks is noteWait for plugins' request hooks, which may take most:
// the user gives a hook up to five minutes (gatewayTimeoutMs), and a
// request waiting for one within that isn't held too long. What it waits
// past most counts toward unroutedMost as before.
func noteHooks(ctx context.Context, most time.Duration) (done func()) {
	u := unroutedOf(ctx)
	if u == nil {
		return func() {}
	}
	u.wmu.Lock()
	u.hookMost += most
	u.wmu.Unlock()
	return u.wait(hooksWait)
}

// waitKind is the time a request spent in one kind of known wait: how
// many of it are under way, since when, and the time before that.
type waitKind struct {
	kind  string
	n     int
	since time.Time
	spent time.Duration
}

// wait begins a known wait of kind, and answers the func that ends it,
// once. A kind of "" is counted but not named: a phase whose time its own
// wait names already.
func (u *unroutedHold) wait(kind string) func() {
	u.wmu.Lock()
	now := time.Now()
	if u.waits == 0 {
		u.since = now
	}
	u.waits++
	var k *waitKind
	if kind != "" {
		for _, x := range u.kinds {
			if x.kind == kind {
				k = x
			}
		}
		if k == nil {
			k = &waitKind{kind: kind}
			u.kinds = append(u.kinds, k)
		}
		if k.n++; k.n == 1 {
			k.since = now
		}
	}
	u.wmu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			if k != nil {
				u.wmu.Lock()
				if k.n--; k.n == 0 {
					k.spent += time.Since(k.since)
				}
				u.wmu.Unlock()
			}
			u.waited()
		})
	}
}

// waited ends a known wait: the last to end adds its time to excused,
// and if unknown fired meanwhile it is set for what is left of it.
func (u *unroutedHold) waited() {
	u.wmu.Lock()
	defer u.wmu.Unlock()
	if u.waits--; u.waits > 0 {
		return
	}
	now := time.Now()
	u.excused += now.Sub(u.since)
	if u.due {
		u.due = false
		u.armUnknown(now, max(unroutedUnknown-u.unknownLocked(now), 0))
	}
}

// unknownLocked is how long the request has been held in no known wait,
// other than while magpie stood still; wmu is held.
func (u *unroutedHold) unknownLocked(now time.Time) time.Duration {
	d := now.Sub(u.f.start) - u.excused - u.ustood
	if u.waits > 0 {
		d -= now.Sub(u.since)
	}
	return d
}

// excusedFor is how long the request has been held in a known wait.
func (u *unroutedHold) excusedFor() time.Duration {
	u.wmu.Lock()
	defer u.wmu.Unlock()
	d := u.excused
	if u.waits > 0 {
		d += time.Since(u.since)
	}
	return d
}

// checkUnknown is unknown's timer: a request held unroutedUnknown in no
// known wait is answered for; one in a wait now is looked at again when
// it ends, and one with time left, when that is up.
func (u *unroutedHold) checkUnknown() {
	u.wmu.Lock()
	now := time.Now()
	u.ustood += stoodStill(now, u.udue, u.waits > 0, u.since)
	u.udue = time.Time{}
	if u.waits > 0 {
		u.due = true
		u.wmu.Unlock()
		return
	}
	if left := unroutedUnknown - u.unknownLocked(now); left > 0 {
		u.armUnknown(now, left)
		u.wmu.Unlock()
		return
	}
	u.wmu.Unlock()
	u.giveUp(true)
}

// waitedBody is a watched request's body: the time spent waiting for it
// to arrive is a known wait, however much of it is read where.
type waitedBody struct {
	io.ReadCloser
	u *unroutedHold
}

func (b waitedBody) Read(p []byte) (int, error) {
	if b.u.bodyStopped.Load() {
		return 0, errBodyStopped
	}
	done := b.u.wait("body")
	defer done()
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		now := time.Now().UnixNano()
		b.u.bodyFirst.CompareAndSwap(0, now)
		b.u.bodyRead.Add(int64(n))
		b.u.bodyLast.Store(now)
	}
	if err != nil {
		b.u.bodyEnded.Store(true)
	}
	return n, err
}

// errBodyStopped is a body read after magpie answered for its request
// while the body was still arriving.
var errBodyStopped = errors.New("magpie stopped reading this request's body: it was still arriving when magpie answered for it")

// inBody is whether u's request is reading its body now.
func (u *unroutedHold) inBody() bool {
	u.wmu.Lock()
	defer u.wmu.Unlock()
	for _, k := range u.kinds {
		if k.kind == "body" {
			return k.n > 0
		}
	}
	return false
}

// bodyArriving is whether the handler has begun reading the body, is
// between two of its reads, and its end hasn't come: less has come than
// the request's own Content-Length says, or, for a body of no said
// length (chunked), no read has met its end yet. The hold can run out in
// the gap between two reads of a trickled body, and a read's absence
// alone answered such a request 504, as if magpie held it of its own (a
// full run raced one out there, #4511); a body short of its length is
// still arriving, and the time is the client's. Not before its first read: a request waiting for body
// room (bodyRoom.take) is held by magpie, whose 503 or 504 says so, and
// its client may have sent the whole body already. A chunked body's
// decoder spends its time between reads too (empty gzip members, #4775
// review), and judged by the read alone it was answered 504 there, as
// magpie's own hold. A body read whole and an empty one are not arriving.
func (u *unroutedHold) bodyArriving() bool {
	d := u.r.ContentLength
	if d == 0 || u.bodyEnded.Load() || d > 0 && u.bodyRead.Load() >= d {
		return false
	}
	u.wmu.Lock()
	defer u.wmu.Unlock()
	read := false
	for _, k := range u.kinds {
		switch k.kind {
		case "body":
			read = true
		case "body room":
			if k.n > 0 {
				return false
			}
		}
	}
	return read
}

// bodySaid is how much of u's request's body had come, when the last of
// it did and at what pace: "12 KB of 3 MB, the last 2s ago, 1.0 KB/s,
// about 49m more at that pace". The pace is from its first byte to its
// last, so it is the hop's, not magpie's wait before reading.
func (u *unroutedHold) bodySaid() string {
	n, d, of := u.bodyRead.Load(), u.r.ContentLength, ""
	if d > 0 {
		of = " of " + byteWord(d)
	}
	if n == 0 {
		return "none" + of
	}
	last := u.bodyLast.Load()
	s := fmt.Sprintf("%s%s, the last %s ago", byteWord(n), of, time.Since(time.Unix(0, last)).Round(100*time.Millisecond))
	if p := bodyPace(n, d, u.bodyFirst.Load(), last); p != "" {
		s += ", " + p
	}
	return s
}

// byteWord is n bytes in B, KB or MB.
func byteWord(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

// unroutedBodyMsg is the error of a request whose body was still arriving
// when it had been held for held: the time went to the client sending it,
// not to magpie, and it says so, with the hop it came through and its
// pace, so the user knows which link to look at.
func unroutedBodyMsg(held time.Duration, body string, from bodyFrom) string {
	hint := ""
	if from.remoteHint() {
		hint = remoteHintSay
	}
	return fmt.Sprintf("magpie stopped this request after %s because its body was still arriving from the client (%s; read: %s), before it could be routed to any provider. The gateway has a fixed upload allowance of two minutes plus one second per 32 KiB received, up to eight extra minutes. Check the connection or proxy between the client and magpie, or compact the conversation and reduce inline images before retrying.%s "+heldSay, held, from.said(), body, hint, heldWhere())
}

// watchUnrouted watches r, counted as f, until the func it answers is
// called as its handler returns.
func (s *Server) watchUnrouted(w http.ResponseWriter, r *http.Request, f *inflight) (http.ResponseWriter, *http.Request, func()) {
	if f == nil || !unroutedWatched(r.URL.Path) {
		return w, r, func() {}
	}
	ctx, cancel := context.WithCancelCause(r.Context())
	u := &unroutedHold{s: s, f: f, w: newHeldWriter(w), cancel: cancel, agent: callerFrom(r).agent, client: clientSeenOf(r), from: bodyFromOf(r), saved: make(chan struct{}), gid: goroutineID()}
	u.callerKey, u.callerKeyAs = callerKeyOf(r.Context())
	// The timers and the context reach u through held alone, let go as
	// the handler returns. A stopped timer is not gone: the runtime keeps
	// it, and its func, in the timer heap of the P that set it until its
	// time comes or that P next tidies its heap, and an idle P never
	// does. Through u a stopped timer kept the request, its body and its
	// context's values up to unroutedMost after the handler returned
	// (#5250: a socket's last 256 KB turn body was kept that way), and a
	// stopped context timer under the request's (a WithTimeout's) kept
	// it through the context's values, this one and the inflight's, for
	// as long (#5250 again).
	held := new(atomic.Pointer[unroutedHold])
	held.Store(u)
	r = r.WithContext(context.WithValue(ctx, unroutedKey{}, held))
	if b, ok := r.Body.(socketPostBody); ok {
		// The whole socket frame arrived before this POST was assembled.
		u.bodyRead.Store(int64(b.Len()))
		u.bodyLast.Store(time.Now().UnixNano())
		u.bodyEnded.Store(true)
	} else if r.Body != nil && r.Body != http.NoBody {
		r.Body = waitedBody{r.Body, u}
	}
	u.r = r
	f.mu.Lock()
	f.unrouted = u
	f.mu.Unlock()
	via := func(m func(*unroutedHold)) func() {
		return func() {
			defer contained("a look at a request not routed yet")
			if u := held.Load(); u != nil {
				m(u)
			}
		}
	}
	u.wmu.Lock()
	now := time.Now()
	du, dm := unroutedStep(unroutedUnknown), unroutedStep(unroutedMost)
	u.udue, u.mdueAt = now.Add(du), now.Add(dm)
	u.unknown = unroutedAfter(du, via((*unroutedHold).checkUnknown))
	u.most = unroutedAfter(dm, via((*unroutedHold).checkMost))
	u.wmu.Unlock()
	show := time.AfterFunc(unroutedShow, via((*unroutedHold).show))
	return u.w, r, func() {
		show.Stop()
		u.wmu.Lock()
		u.unknown.Stop()
		u.most.Stop()
		u.wmu.Unlock()
		held.Store(nil)
		f.mu.Lock()
		// a timer that fired as the handler returned does nothing now
		u.over = true
		// nor does the request in flight reach u: its context's value
		// (inflightOf) is kept by a stopped context timer as u's own is
		if f.unrouted == u {
			f.unrouted = nil
		}
		shown := u.shown
		if !u.ended {
			u.shown = nil
		}
		f.mu.Unlock()
		if shown != nil && !u.ended {
			// it was answered with no route of its own: it is the
			// usage log's, as before
			s.trace.drop(shown)
		}
		cancel(context.Canceled)
	}
}

// show begins the route that shows the request on the Routing page, as
// routing, while nothing else does.
func (u *unroutedHold) show() {
	f := u.f
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.begun) > 0 || u.shown != nil || u.ended || u.over {
		return
	}
	u.showLocked()
}

// showLocked begins the route that shows it; f.mu is held.
func (u *unroutedHold) showLocked() {
	asked, _ := u.asked.Load().(string)
	rt := Route{Time: u.f.start, Agent: u.agent, Session: u.f.session, Model: asked, Provider: "magpie"}
	if rt.Agent == "" {
		rt.Agent = u.f.agent
	}
	if u.f.redacting() {
		rt.Phase = phaseRedact
	}
	rt.CallerKey, rt.CallerKeyName = u.callerKey, u.callerKeyAs
	rt.Client, rt.ClientName, rt.ClientFwd = u.client.shown()
	u.shown = u.s.trace.begin(rt)
}

// routed is the request's own route begun: the one that showed it goes.
func (u *unroutedHold) routed() (drop *Route) {
	if u.ended {
		return nil
	}
	drop, u.shown = u.shown, nil
	return drop
}

// giveUp answers the request with an error, when no route was begun for it
// and its handler wrote nothing, ends its context, and says on its route
// and in the log what held it. unknown: it was held unroutedUnknown in no
// wait magpie knows of, rather than unroutedMost other than masking and
// earned upload time.
func (u *unroutedHold) giveUp(unknown bool) {
	f := u.f
	f.mu.Lock()
	if len(f.begun) > 0 || u.ended || u.over {
		f.mu.Unlock()
		return
	}
	held := time.Since(f.start).Round(time.Second)
	msg, where, status := unroutedMsg(held, u.masking.Load() > 0), "", http.StatusGatewayTimeout
	switch {
	case unknown:
		where = fmt.Sprintf(" %s of it in no wait magpie knows of", unroutedUnknown)
	case u.masking.Load() > 0:
		where = " masking it"
	case u.inBody() || u.bodyArriving():
		// the client was still sending it (heatonz on Discord: 2m0s
		// "without routing" with the body half in): a 408 says whose
		// the time was, and an SDK sends it again at once
		where = " its body still arriving (" + u.bodySaid() + ")"
		msg, status = unroutedBodyMsg(held, u.bodySaid(), u.from), http.StatusRequestTimeout
	}
	f.mu.Unlock()
	// The report is taken while it is still held, so before it is
	// answered: the answer says Connection: close, and once its client
	// has it and closes, the request's context ends and what held it lets
	// go (#4300). Taken after, it could name no wait under way, and the
	// stacks would show it gone. It is taken out of f.mu: the goroutine
	// dump is no wait for what begins a route.
	asked, _ := u.asked.Load().(string)
	who := cmpOr(u.agent, cmpOr(f.agent, "?"))
	said := cmpOr(where, " not masking it")
	waits := u.waitsSaid() + stoodSaid(u.stood())
	own := heldOwn(u.gid)
	report := u.s.heldReport(u, held, status, who, asked, said, own)
	// Saved before it is answered too, so the route the answer finds
	// names it (#4200); out of f.mu, as it is a file written.
	name, err := writeHeld(report)
	f.mu.Lock()
	if len(f.begun) > 0 || u.ended || u.over || !u.w.claim() {
		// routed, answered or let go meanwhile, or the handler is
		// answering: the report is of nothing stopped
		f.mu.Unlock()
		if err == nil {
			os.Remove(filepath.Join(HeldDir(), name))
		}
		return
	}
	u.ended = true
	defer close(u.saved)
	if u.shown == nil {
		u.showLocked()
	}
	shown := u.shown
	// The route is final before the answer goes (#4200): a client that
	// reads the 504 and looks at the Routing page at once finds the
	// request stopped, with its error and its report, not still routing.
	saved := ""
	if err != nil {
		saved = "; its report could not be saved: " + err.Error()
		name = ""
	} else {
		saved = "; its report is " + filepath.Join(HeldDir(), name)
	}
	u.s.trace.update(shown, func(r *Route) {
		r.Done, r.Status, r.Error, r.Millis = true, status, msg, time.Since(r.Time).Milliseconds()
		if name != "" {
			r.Held = name
		}
	})
	u.w.send(unroutedProto(u.r.URL.Path), status, msg)
	if status == http.StatusRequestTimeout {
		// and the handler reads no more of it: its read ends now, not at
		// the next idle limit, and the connection goes with the answer
		u.bodyStopped.Store(true)
		_ = http.NewResponseController(u.w.w).SetReadDeadline(time.Now())
	}
	f.mu.Unlock()
	if hook := heldAnswered.Load(); hook != nil {
		(*hook)(u)
	}
	u.cancel(errUnrouted)
	log.Printf("gateway: %s %s for %s from %s held %s before routing,%s%s, standing at %s; stopped with %d%s%s", u.r.Method, u.r.URL.Path, cmpOr(asked, "?"), who, held, said, waits, cmpOr(own.at, "?"), status, saved, unroutedStacks())
}

// stoodSaid says, "; " before it, how long magpie stood still while it
// held the request, or "" when its timers found it never did.
func stoodSaid(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	return fmt.Sprintf("; magpie stood still %s of it, not counted", d.Round(100*time.Millisecond))
}

// unroutedMsg is the error of a request held for held before routing:
// one held while it was masked, with Settings → Privacy & Security's local model on,
// waited for that model (#3682), and is told so, and how to send without
// waiting for it. Masking's time no longer counts toward unroutedMost,
// so that is a masking begun as the rest of the wait ran out.
func unroutedMsg(held time.Duration, masking bool) string {
	if masking && modelOn() {
		why := ""
		if b := modelBusy(); b != "" {
			why = " (" + b + ")"
		}
		return fmt.Sprintf("magpie held this request for %s waiting for the local masking model (Settings → Privacy & Security) to mask it%s, so it was stopped rather than sent masked by the rules alone. Send it again. To send requests without waiting for the model, turn it off in Settings → Privacy & Security.", held, why)
	}
	if masking {
		return fmt.Sprintf("magpie held this request for %s while masking it (Settings → Privacy & Security), before routing it to any provider, so it was stopped rather than left waiting. Send it again. "+heldSay, held, heldWhere())
	}
	return fmt.Sprintf("magpie held this request for %s without routing it to any provider, so it was stopped rather than left waiting. Send it again. "+heldSay, held, heldWhere())
}

// heldSay is where the error of a request held too long sends its user:
// the report magpie saved of it (heldReport), which a desktop app's user
// can reach, where its log goes only to a stderr nobody sees.
const heldSay = "If it keeps happening, report it with the report magpie saved of where it was held: Copy Report on this request on magpie's Routing page, or the newest file in %s."

// modelOn and modelBusy are internal/masking's, a test's
// to stand in for.
var modelOn, modelBusy = masking.ModelOn, masking.ModelBusy

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// unroutedDumped is when the goroutines were last written to the log for
// a held request: one dump says where, and a burst of held requests
// writes it once.
var unroutedDumped atomic.Int64

// unroutedStacks is every goroutine's stack, alike ones counted once, for
// the log at most once in ten minutes; "" otherwise.
func unroutedStacks() string {
	now := time.Now().UnixNano()
	last := unroutedDumped.Load()
	if last != 0 && now-last < int64(10*time.Minute) || !unroutedDumped.CompareAndSwap(last, now) {
		return ""
	}
	var b bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&b, 1)
	const most = 256 << 10
	if b.Len() > most {
		b.Truncate(most)
	}
	return "; where every goroutine stood:\n" + b.String()
}
