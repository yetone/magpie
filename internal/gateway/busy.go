package gateway

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/awake"
)

// Busy is what a restart of the magpie serving the gateway would cut
// short (#577): the agents' requests in flight — a reply streaming, an
// image being made — and the turns of Claude Code run through the
// subscription bridge waiting on their caller's tool results, whose
// Claude Code lives only in this process. A request in flight is one
// that does work (not a GET: the model lists, the info another magpie
// asks for every 15 s); the bridge's own helper calls are not counted
// apart, a turn waiting on them being in Tools. Last is when the last
// counted request ended, so a caller can tell a tool chain's gap — the
// agent running a tool between two requests — from the end of its turn.
//
// Bridge and BridgeLast are the same for the bridge's turns alone, which
// a restart that hands the gateway over (handover.go) still waits for:
// their Claude Code lives in this process, and only here can the turn go
// on. Every other request finishes in the magpie that hands over while
// the new one takes the next.
type Busy struct {
	Requests   int       `json:"requests"`
	Tools      int       `json:"tools"`
	Last       time.Time `json:"-"`
	Bridge     int       `json:"-"`
	BridgeLast time.Time `json:"-"`
}

// Any is whether there is anything in flight.
func (b Busy) Any() bool { return b.Requests > 0 || b.Tools > 0 }

// Busy says what is in flight at the gateway now.
func (s *Server) Busy() Busy {
	b := Busy{Requests: int(s.inFlight.Load()), Tools: s.subscription.parked(), Bridge: int(s.bridgeInFlight.Load())}
	if n := s.lastDone.Load(); n != 0 {
		b.Last = time.Unix(0, n)
	}
	if n := s.bridgeDone.Load(); n != 0 {
		b.BridgeLast = time.Unix(0, n)
	}
	return b
}

// InFlight is how many of the agents' requests are in flight (Busy's
// Requests), read from its counter alone: no lock a request takes.
func (s *Server) InFlight() int { return int(s.inFlight.Load()) }

// Output is the reply tokens the gateway has written to the agents so
// far, estimated from each reply's content at its model's learned rate
// (liveRates), the replies ended included: a count that grows as replies
// stream, so two reads a second apart are the tokens a second between
// them, all in flight together. Rated is whether a reply in flight has
// written tokens at a known rate; before one has (none written yet, or a
// model with no rate learned), Output says nothing of the pace, and the
// Mac's menu bar bird beats by the requests in flight instead
// (gui/traybusy.go). It is read once a second at most, while requests
// are in flight; a request pays nothing for it but an estimate as it
// ends.
func (s *Server) Output() (tokens int64, rated bool) {
	s.active.mu.Lock()
	tokens = s.active.ended
	ls := make([]*liveRow, 0, len(s.active.m))
	for _, f := range s.active.m {
		if l := f.live.Load(); l != nil {
			ls = append(ls, l)
		}
	}
	// read under mu: a reply that ends meanwhile is counted once
	for _, l := range ls {
		if t := l.tokens(); t > 0 {
			tokens += t
			rated = true
		}
	}
	s.active.mu.Unlock()
	return tokens, rated
}

// awakeState is what awake.Keep holds sleep off for: the agents' requests
// in flight and when the last ended, the turns running a tool their last
// reply asked for, and whether other computers reach the gateway — shared
// on the network, listening beyond loopback, taking tunnels in, or at a
// public address —
// whose agents' next request can come at any time.
func (s *Server) awakeState() awake.State {
	b := s.Busy()
	busy := b.Any() || s.trace.toolRuns.any(time.Now())
	return awake.State{Busy: busy, Last: b.Last, Shared: remoteKeyed() || tunnelsOn() || publicURL() != ""}
}

// toolRunMax is how long after a reply asked its agent to run a tool the
// turn still counts as running it. The agent sends nothing while its tool
// runs, and a build or a test suite runs for longer than awake.Grace
// (aooo_han on X: with Prevent sleep on, the Mac slept "after a while").
// An agent closed while its tool ran, or a reply read wrong as calling a
// tool, sends nothing to say so: such a turn keeps the computer awake an
// hour at most.
const toolRunMax = time.Hour

// toolRuns are the agents' turns whose last reply asked them to run a
// tool, and when that reply ended, by session (sessionTurnKey): turns
// going on with no request in flight. Busy.Tools counts the same for the
// subscription bridge's turns, which it serves itself; these are every
// agent's. A reply that called no tool ends its turn, and a failed or cut
// one (as turnFinal reads it) leaves the next step to the agent: it asks
// again, a request in flight, or stops.
type toolRuns struct {
	mu sync.Mutex
	m  map[string]time.Time
}

// end is a request of a turn ending (trace.update, beside turns.end).
func (tr *toolRuns) end(r *Route, now time.Time) {
	if !r.turn {
		return // made on the side, or a subagent's: its parent's turn is the one
	}
	k := sessionTurnKey(r)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.dropOld(now)
	if r.Status < 400 && r.Error == "" && r.tools.called() && !r.tools.unfinished() {
		if tr.m == nil {
			tr.m = map[string]time.Time{}
		}
		tr.m[k] = now
		return
	}
	delete(tr.m, k)
}

// any is whether a turn is running a tool at now.
func (tr *toolRuns) any(now time.Time) bool {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.dropOld(now)
	return len(tr.m) > 0
}

func (tr *toolRuns) dropOld(now time.Time) {
	for k, at := range tr.m {
		if now.Sub(at) >= toolRunMax {
			delete(tr.m, k)
		}
	}
}

// CodexBusy is how many of Codex's requests are in flight and when its
// last ended: a turn of the Codex app's that a restart of its app-server
// would cut short (provider.KeepCodexAppOnItsProvider). Other agents'
// requests don't hold it.
func (s *Server) CodexBusy() (int, time.Time) {
	n := 0
	s.active.mu.Lock()
	for _, f := range s.active.m {
		if f.codex {
			n++
		}
	}
	s.active.mu.Unlock()
	var last time.Time
	if d := s.codexDone.Load(); d != 0 {
		last = time.Unix(0, d)
	}
	return n, last
}

// bridgeTurn counts a turn served through the subscription bridge for
// Busy.Bridge until done is called.
func (s *Server) bridgeTurn() (done func()) {
	s.bridgeInFlight.Add(1)
	return func() {
		s.bridgeDone.Store(time.Now().UnixNano())
		s.bridgeInFlight.Add(-1)
	}
}

// counted is h with its requests counted for Busy.
func (s *Server) counted(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions || strings.HasPrefix(r.URL.Path, "/_magpie/") || strings.HasPrefix(r.URL.Path, "/mcp/") {
			h.ServeHTTP(w, r)
			return
		}
		if s.inFlight.Add(1) == 1 {
			busyEdged()
		}
		r, done := s.active.add(r)
		shut := func() {}
		if f := inflightOf(r.Context()); f != nil {
			f.mu.Lock()
			f.tr = &s.trace
			f.curves = &s.curves
			f.mu.Unlock()
			// the session's curve counts it in flight, its tool gaps
			// being the time between
			shut = s.curves.open(f.agent, f.session)
		}
		w, r, unwatch := s.watchUnrouted(w, r, inflightOf(r.Context()))
		defer func() {
			// a panic is net/http's to recover, as before; the routes it
			// left in flight end first (#2386)
			if p := recover(); p != nil {
				s.endBroken(inflightOf(r.Context()))
				defer panic(p)
			}
			unwatch()
			shut()
			done()
			s.lastDone.Store(time.Now().UnixNano())
			s.idle.ended.Store(int64(monoNow()))
			if f := inflightOf(r.Context()); f != nil && f.codex {
				s.codexDone.Store(time.Now().UnixNano())
			}
			if s.inFlight.Add(-1) == 0 {
				s.armRelease(s.idle.restFor())
				busyEdged()
			}
		}()
		h.ServeHTTP(w, r)
	})
}

// busyEdge is told when a gateway's first request goes in flight and when
// its last ends: the Mac's menu bar bird, which shows requests in flight
// (gui/traybusy.go). It runs on the request's goroutine, so it must not
// block; it is called on those two edges only, never on a request that
// starts or ends beside others. Nil, the default, costs a load.
var busyEdge atomic.Pointer[func()]

// OnBusyEdge sets what is told of the edges (busyEdge); nil stops it.
func OnBusyEdge(f func()) {
	if f == nil {
		busyEdge.Store(nil)
		return
	}
	busyEdge.Store(&f)
}

func busyEdged() {
	if f := busyEdge.Load(); f != nil {
		(*f)()
	}
}

// busyCounters are the Server's counts for Busy.
type busyCounters struct {
	inFlight atomic.Int64
	lastDone atomic.Int64 // unix ns
	active   inflights    // what each is, for /v1/magpie/concurrency
	// the subscription bridge's turns among them, and when the last ended
	bridgeInFlight atomic.Int64
	bridgeDone     atomic.Int64 // unix ns
	// when Codex's last request ended (CodexBusy)
	codexDone atomic.Int64 // unix ns
	// handing back what requests left once it rests (idle_memory.go)
	idle idleMemory
	// and what long requests left once they are read (settled_memory.go)
	settled settledMemory
	// each session's output speed, for the Sessions page (session_speed.go)
	curves curveMeter
}

// parked is how many runs wait on their caller's tool results.
func (b *subscriptionBridge) parked() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	runs := make([]*subscriptionRun, 0, len(b.runs))
	for _, run := range b.runs {
		runs = append(runs, run)
	}
	b.mu.Unlock()
	n := 0
	for _, run := range runs {
		run.mu.Lock()
		if !run.closed && !run.parkedAt.IsZero() {
			n++
		}
		run.mu.Unlock()
	}
	return n
}
