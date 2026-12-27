package gateway

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// The route-events feed (#3387, joe21_eee on Discord, sywyyhykkk on
// GitHub): a display on the LAN, an ESP32 screen, shows every agent's
// requests as they are routed (started, each try, its first content,
// fallback, done) without knowing their sessions, which
// /v1/magpie/route asks for, and without the full trace, which names
// accounts, folders and errors and is told to this computer alone.
//
// GET routeSnapshotPath is the requests going now and a cursor; GET
// routeEventsPath?after=<cursor> streams each change after it as SSE. A
// route here is routeActivity, an allow list of fields, never a Route
// with some taken out. They are told as the usage log is: to this
// computer, and to another with an enabled gateway key while magpie is
// shared (a read-only key reads them too, readOnlyRoutes), never to a
// key held to a budget, models or accounts, which is told no one else's
// requests.
const (
	routeSnapshotPath = "/v1/magpie/route-events/snapshot"
	routeEventsPath   = "/v1/magpie/route-events"
	// routeEventsKeep is how many changes the feed keeps for a reader
	// that fell behind, or reconnects with the cursor it last had
	routeEventsKeep = 512
	// routeEventsBeat is how often an idle stream is sent a heartbeat,
	// and the longest a key turned off keeps an idle stream open
	routeEventsBeat = 15 * time.Second
)

// routeEventsRecheck is how often a stream with changes to send asks
// again whether its key is still on (a var for the tests)
var routeEventsRecheck = time.Second

// routeEventsRefused is what another machine is told while magpie isn't
// shared with it.
const routeEventsRefused = "magpie's routing events are told to another machine only when magpie is shared on the local network (Settings → Network and sharing → Share on local network) and the request carries an enabled gateway key (Authorization: Bearer <key> or x-api-key: <key>); a read-only key reads them too"

// routeActivity is what the feed tells of a request. ID is the route's,
// never a session's, an account's or a key's; Attempt counts from 1.
type routeActivity struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Agent    string    `json:"agent"`
	Provider string    `json:"provider,omitempty"`
	Model    string    `json:"model,omitempty"`
	Attempt  int       `json:"attempt"`
	Fallback bool      `json:"fallback"`
	Phase    string    `json:"phase"`
	Status   int       `json:"status,omitempty"`
	Failed   bool      `json:"failed,omitempty"`
	Millis   int64     `json:"ms,omitempty"`
	TTFT     int64     `json:"ttft_ms,omitempty"`
}

// The phases a route is in.
const (
	phaseStarted    = "started"      // no try yet
	phaseAttempt    = "attempt"      // its last try is out
	phaseResponding = "responding"   // its last try's content is coming
	phaseTryDone    = "attempt_done" // its last try ended, the next not yet out
	phaseDone       = "done"         // answered, one way or the other
	phaseDropped    = "dropped"      // gone from the trace unfinished (drop, trim)
)

func activityOf(r *Route) routeActivity {
	a := routeActivity{ID: strconv.FormatInt(r.ID, 36), Time: r.Time, Agent: r.Agent,
		Phase: phaseStarted, Attempt: len(r.Tries)}
	if n := len(r.Tries); n > 0 {
		tr := r.Tries[n-1]
		a.Model, a.Status, a.Millis, a.TTFT = cmp.Or(tr.Served, tr.Model), tr.Status, tr.Millis, cmp.Or(tr.TTFT, tr.firstMs)
		a.Failed, a.Fallback, a.Phase = (tr.Error != "" || tr.Status >= 400) && !usage.CanceledBy(tr.Status, tr.Error), n > 1, phaseAttempt
		// a try's ID is its seat's, which names an account or a key's
		// fingerprint: only the seat's provider is told
		for _, seat := range r.Order {
			if seat.ID == tr.ID && seat.Model == tr.Model {
				a.Provider = seat.Provider
				break
			}
		}
		if a.TTFT > 0 {
			a.Phase = phaseResponding
		}
		if tr.Done {
			a.Phase = phaseTryDone
		}
	}
	if r.Done {
		a.Phase, a.Status, a.Millis = phaseDone, r.Status, r.Millis
		// one its agent canceled is no failure (usage.CanceledBy), as the
		// Routing page and the usage log count it
		a.Failed = (r.Status >= 400 || r.Error != "") && !usage.CanceledBy(r.Status, r.Error)
	}
	return a
}

func activityChange(before, after routeActivity) string {
	switch {
	case after.Phase == phaseDone && before.Phase != phaseDone:
		return "request_finished"
	case after.Attempt > before.Attempt:
		return "attempt_started"
	case after.Phase == phaseTryDone && before.Phase != phaseTryDone:
		return "attempt_finished"
	case after.TTFT > 0 && before.TTFT == 0:
		return "first_content"
	default:
		return "route_changed"
	}
}

// firstContent is a try's firstToken.onFirst: it tells the route's last
// try, still going, that its first content came ms after it began.
func (t *trace) firstContent(r *Route) func(int64) {
	return func(ms int64) {
		t.update(r, func(r *Route) {
			if n := len(r.Tries); n > 0 && !r.Tries[n-1].Done {
				r.Tries[n-1].firstMs = max(ms, 1)
			}
		})
	}
}

type routeActivityEvent struct {
	Cursor string `json:"cursor"`
	Kind   string `json:"kind"`
	// Active is how many requests were going once this change was made
	Active int           `json:"active"`
	Route  routeActivity `json:"route"`
}

// routeActivityLog is the feed's last routeEventsKeep changes, a ring
// held under trace.mu: a request that begins and ends between two reads
// is told step by step, not as its end alone. epoch is this process's,
// so a cursor from before a restart is told to take a snapshot.
type routeActivityLog struct {
	epoch  string
	seq    int64
	events []routeActivityEvent
}

func (l *routeActivityLog) init() {
	if l.epoch == "" {
		l.epoch = rand.Text()
		l.events = make([]routeActivityEvent, routeEventsKeep)
	}
}

func (l *routeActivityLog) cursor() string {
	return l.epoch + ":" + strconv.FormatInt(l.seq, 10)
}

// after is every change after cursor; false when cursor isn't one of
// this process's, or the changes after it are no longer all kept.
func (l *routeActivityLog) after(cursor string) ([]routeActivityEvent, bool) {
	epoch, raw, ok := strings.Cut(cursor, ":")
	n, err := strconv.ParseInt(raw, 10, 64)
	if !ok || err != nil || epoch != l.epoch || n < 0 || n > l.seq || n < l.seq-routeEventsKeep {
		return nil, false
	}
	out := make([]routeActivityEvent, 0, l.seq-n)
	for i := n; i < l.seq; i++ {
		out = append(out, l.events[i%routeEventsKeep])
	}
	return out, true
}

// noteActivity records a change of r, under t.mu: none once r left the
// trace unfinished and the feed was told it went (noteDropped), though
// the request that holds r goes on writing to it.
func (t *trace) noteActivity(r *Route, kind string) {
	if r.offFeed {
		return
	}
	l := &t.activity
	l.init()
	l.seq++
	l.events[(l.seq-1)%routeEventsKeep] = routeActivityEvent{l.cursor(), kind, t.going(), activityOf(r)}
}

// noteDropped tells the feed r left the trace unfinished, under t.mu,
// after it was taken off t.routes.
func (t *trace) noteDropped(r *Route) {
	if r.offFeed {
		return
	}
	l := &t.activity
	l.init()
	l.seq++
	a := activityOf(r)
	a.Phase = phaseDropped
	l.events[(l.seq-1)%routeEventsKeep] = routeActivityEvent{l.cursor(), "request_dropped", t.going(), a}
	r.offFeed = true
}

// going counts the requests still going, under t.mu.
func (t *trace) going() int {
	n := 0
	for _, r := range t.routes {
		if !r.Done {
			n++
		}
	}
	return n
}

// routeEventsAllowed: r may read the feed. It is answered as the usage
// log's routes are (usageSummary), and refused otherwise.
func routeEventsAllowed(w http.ResponseWriter, r *http.Request) bool {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, routeEventsRefused)
		return false
	}
	return !refuseHeld(w, r, "this gateway key is held to a budget, models or accounts, so it is told no one else's routing: GET /v1/magpie/usage/requests tells it its own calls")
}

// activitySnapshot is the requests going now, by id, and the cursor of
// the last change, read together.
func (t *trace) activitySnapshot() (string, []routeActivity) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.activity.init()
	routes := []routeActivity{}
	for _, r := range t.routes {
		if !r.Done && !r.offFeed {
			routes = append(routes, activityOf(r))
		}
	}
	return t.activity.cursor(), routes
}

func (s *Server) routeSnapshot(w http.ResponseWriter, r *http.Request) {
	if !routeEventsAllowed(w, r) {
		return
	}
	cursor, routes := s.trace.activitySnapshot()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"cursor": cursor, "active": len(routes), "routes": routes})
}

// routeEvents streams the feed's changes after a cursor (Last-Event-ID,
// else ?after=). It ends when the client goes, when the gateway stops
// serving (streamsEnding: Shutdown would wait its whole drain for it),
// when the key it came with is turned off, removed or runs out, and when
// magpie stops being shared with a reader on another machine.
func (s *Server) routeEvents(w http.ResponseWriter, r *http.Request) {
	if !routeEventsAllowed(w, r) {
		return
	}
	cursor := r.Header.Get("Last-Event-ID")
	if cursor == "" {
		cursor = r.URL.Query().Get("after")
	}
	still := newStreamCheck(r)
	t := &s.trace
	beat := time.NewTicker(routeEventsBeat)
	defer beat.Stop()
	out := newEventsOut(w)
	defer out.end()
	for {
		t.mu.Lock()
		t.activity.init()
		events, ok := t.activity.after(cursor)
		if t.wake == nil {
			t.wake = make(chan struct{})
		}
		wake := t.wake
		t.mu.Unlock()
		if !ok {
			reset := map[string]string{"error": "snapshot_required", "snapshot": routeSnapshotPath}
			if out.started {
				out.event("reset", "", reset)
				out.flush()
			} else {
				writeJSON(w, http.StatusConflict, reset)
			}
			return
		}
		if !out.start() {
			return
		}
		if len(events) > 0 {
			if !still.ok() {
				return
			}
			for _, event := range events {
				if !out.event("route", event.Cursor, event) {
					return
				}
				cursor = event.Cursor
			}
			if !out.flush() {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.streamsEnding():
			return
		case <-wake:
		case <-beat.C:
			if !still.now() || !out.event("heartbeat", "", struct{}{}) || !out.flush() {
				return
			}
		}
	}
}

// streamCheck is whether the reader of a stream (the route events, the
// usage stream) may still be told it: the key it came with still on by the
// same secret (one rotated ends what its old secret opened), a key held to
// nothing then not held to a budget, models or accounts since, and a
// reader from elsewhere still answered (keyedFrom: sharing, or the
// tunnel on this computer it came through). It is read again
// at most once routeEventsRecheck, as it reads the key store and settings
// from disk under the lock every request's key check takes.
type streamCheck struct {
	r       *http.Request
	who     access.Identity
	remote  bool
	checked time.Time
}

func newStreamCheck(r *http.Request) *streamCheck {
	return &streamCheck{r: r, who: access.Caller(r.Context()), remote: !local(r)}
}

func (c *streamCheck) ok() bool {
	if time.Since(c.checked) < routeEventsRecheck {
		return true
	}
	c.checked = time.Now()
	if c.who.KeyID != "" {
		now, on := access.Lately(c.who)
		if !on || heldKey(now) && !heldKey(c.who) {
			return false
		}
	}
	return !c.remote || keyedFrom(c.r)
}

// now reads it again, however lately it was read: an idle stream's
// heartbeat ends one whose key went.
func (c *streamCheck) now() bool {
	c.checked = time.Time{}
	return c.ok()
}

// eventsOut writes a stream of server-sent events, each write given 10s.
type eventsOut struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	started bool
}

func newEventsOut(w http.ResponseWriter) *eventsOut {
	return &eventsOut{w: w, rc: http.NewResponseController(w)}
}

// start sends the stream's head once, and says whether it went.
func (o *eventsOut) start() bool {
	if o.started {
		return true
	}
	_ = o.rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	o.w.Header().Set("Content-Type", "text/event-stream")
	o.w.Header().Set("Cache-Control", "no-store")
	o.w.Header().Set("X-Accel-Buffering", "no")
	o.w.WriteHeader(http.StatusOK)
	o.started = true
	return o.rc.Flush() == nil
}

func (o *eventsOut) event(event, id string, data any) bool {
	b, err := json.Marshal(data)
	if err != nil {
		return false
	}
	_ = o.rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if id != "" {
		if _, err = fmt.Fprintf(o.w, "id: %s\n", id); err != nil {
			return false
		}
	}
	_, err = fmt.Fprintf(o.w, "event: %s\ndata: %s\n\n", event, b)
	return err == nil
}

func (o *eventsOut) flush() bool { return o.rc.Flush() == nil }

func (o *eventsOut) end() { _ = o.rc.SetWriteDeadline(time.Time{}) }

// streamsEnding closes once the gateway stops serving.
func (s *Server) streamsEnding() <-chan struct{} {
	s.endingOnce.Do(func() { s.ending = make(chan struct{}) })
	return s.ending
}

// endStreams ends every stream waiting on streamsEnding.
func (s *Server) endStreams() {
	s.streamsEnding()
	s.endOnce.Do(func() { close(s.ending) })
}
