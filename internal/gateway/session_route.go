package gateway

// GET /v1/magpie/route: where a session's turn went, for an agent's UI to
// show while the reply is still on its way (#405). Routing decides the
// member, and a group's decision model the effort, before the vendor is
// asked; each fallback is in the trace as it happens. This tells one
// session's latest route from the trace, nothing the trace doesn't hold.
//
// With ?id=, one route by its id, live or from the history: another
// magpie's Routing page asks it for the route a reply to it named
// (routeHeader, remote_route.go), to show what this one did with the
// request behind its own step.

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// routeWaitMax caps how long one ask waits for the route to change.
const routeWaitMax = 60 * time.Second

// SessionRoute is a session's latest request as routing has it so far.
type SessionRoute struct {
	ID          int64        `json:"id"`
	Time        time.Time    `json:"time"`
	Kind        string       `json:"kind,omitempty"`         // a side call's: a title, a subagent…
	Asked       string       `json:"asked"`                  // the model as the agent asked
	AskedEffort string       `json:"asked_effort,omitempty"` // the reasoning it asked for
	AskedTier   string       `json:"asked_tier,omitempty"`   // the service tier it asked for
	Group       string       `json:"group,omitempty"`        // the routing group's id, when it asked one
	GroupName   string       `json:"group_name,omitempty"`   // and its name
	Routing     string       `json:"routing,omitempty"`      // how the group, or else the provider first in its order, routes (Weighed.Routing)
	Rule        *RuleHit     `json:"rule,omitempty"`         // the group's rules, as the Routing page has them
	Nested      []NestedRule `json:"nested,omitempty"`
	// Model and Effort: the try under way, or the last, as provider/model
	// and the reasoning it was sent at
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Tier and TierServed: the service tier that try went out at, and the
	// one its reply said it ran at, when it said one (#1784)
	Tier       string     `json:"tier,omitempty"`
	TierServed string     `json:"tier_served,omitempty"`
	Served     string     `json:"served,omitempty"` // the model the reply says answered
	Tries      []RouteTry `json:"tries"`
	Done       bool       `json:"done"`
	Status     int        `json:"status,omitempty"`
	Error      string     `json:"error,omitempty"`
	Millis     int64      `json:"ms,omitempty"`
	TTFT       int64      `json:"ttft_ms,omitempty"`
}

// RouteTry is one member trying the request: each failed one was fallen
// over from.
type RouteTry struct {
	Model string `json:"model"` // provider/model
	// Name: its provider's name; Who: the account, or the key's name or
	// its masked self, as Weighed.Who, never told a held key (heldKey);
	// Kind: "account", "key" or "provider"
	Name   string `json:"name,omitempty"`
	Who    string `json:"who,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Tier: the service tier it went out at; TierServed: the one its
	// reply said it ran at
	Tier       string `json:"tier,omitempty"`
	TierServed string `json:"tier_served,omitempty"`
	Done       bool   `json:"done"`
	Status     int    `json:"status,omitempty"`
	Fail       string `json:"fail,omitempty"` // why it failed, as the trace tells it
	Millis     int64  `json:"ms,omitempty"`
}

func sessionRouteOf(r Route) SessionRoute {
	out := SessionRoute{ID: r.ID, Time: r.Time, Kind: r.Kind, Asked: r.Model, AskedEffort: r.Effort, AskedTier: r.Tier, Rule: r.Rule, Nested: r.Nested,
		Served: r.Served, Tries: []RouteTry{}, Done: r.Done, Status: r.Status, Error: r.Error, Millis: r.Millis, TTFT: r.TTFT}
	if r.Group != nil {
		out.Group, out.GroupName, out.Routing = r.Group.ID, r.Group.Name, r.Group.Routing
	} else if len(r.Order) > 0 {
		out.Routing = r.Order[0].Routing
	}
	// a try names its seat, whose provider is in the order weighed
	seatOf := func(id string) Weighed {
		for _, ws := range [][]Weighed{r.Order, r.Left} {
			for _, w := range ws {
				if w.ID == id {
					return w
				}
			}
		}
		return Weighed{Provider: r.Provider}
	}
	for _, t := range r.Tries {
		model, w := t.Model, seatOf(t.ID)
		if w.Provider != "" && model != "" {
			model = w.Provider + "/" + model
		}
		out.Tries = append(out.Tries, RouteTry{Model: model, Name: w.Name, Who: w.Who, Kind: w.Kind, Effort: t.Effort, Tier: t.Tier, TierServed: t.TierServed, Done: t.Done, Status: t.Status, Fail: t.Fail, Millis: t.Millis})
	}
	if n := len(out.Tries); n > 0 {
		out.Model, out.Effort = out.Tries[n-1].Model, out.Tries[n-1].Effort
		out.Tier, out.TierServed = out.Tries[n-1].Tier, out.Tries[n-1].TierServed
	}
	return out
}

// sessionRoute answers GET /v1/magpie/route?session=<id>, or with the
// session in X-Magpie-Session (or the agent's own session header): the
// session's latest route, null before it has one. With after=<seq> and
// wait=<seconds> it waits, up to a minute, for the route to change past
// seq. Like the quotas, it answers this machine, and another only with the
// shared gateway's key. A key held to a budget, models or accounts is told
// only the routes of its own requests (#1981): a session id is not a
// secret the key can be trusted to lack.
func (s *Server) sessionRoute(w http.ResponseWriter, r *http.Request) {
	if !local(r) && !sharedWith(r) {
		writeError(w, provider.Chat, http.StatusForbidden, "magpie's routes are told to another machine only when magpie is shared on the local network (Settings → Network and sharing → Share on local network) and the request carries its API key (Authorization: Bearer <key> or x-api-key: <key>)")
		return
	}
	q := r.URL.Query()
	held := ""
	if who := access.Caller(r.Context()); heldKey(who) {
		held = who.KeyID
	}
	if q.Has("id") {
		s.routeByID(w, r, held)
		return
	}
	session := strings.TrimSpace(q.Get("session"))
	if len(session) > 128 {
		session = session[:128] // as sessionOf keeps it
	}
	if session == "" {
		session = sessionOf(r.Header)
	}
	if session == "" {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the session: ?session=<id> or the "+SessionHeader+" header")
		return
	}
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	secs, _ := strconv.ParseFloat(q.Get("wait"), 64)
	wait := min(time.Duration(secs*float64(time.Second)), routeWaitMax)
	seq, route := s.trace.sessionLatest(r.Context(), session, held, after, wait)
	out := map[string]any{"session": session, "seq": seq, "route": nil}
	if route != nil {
		out["route"] = toldRoute(*route, held != "")
	}
	writeJSON(w, 200, out)
}

// toldRoute is r as a caller is told it: a key held to a budget, models
// or accounts is told nothing of this magpie's accounts (heldRefused), so
// not who each try went to.
func toldRoute(r Route, held bool) SessionRoute {
	out := sessionRouteOf(r)
	if held {
		for i := range out.Tries {
			out.Tries[i].Who = ""
		}
	}
	return out
}

// routeByID answers GET /v1/magpie/route?id=<route id>[&at=<unix
// seconds>]: that route, live from the trace or else from the history of
// the day at (today when it isn't given) and the days beside it; 404 when
// neither has it. A held key is told only a route of its own requests.
func (s *Server) routeByID(w http.ResponseWriter, r *http.Request, held string) {
	q := r.URL.Query()
	id, err := strconv.ParseInt(q.Get("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the route: ?id=<its id>, as a reply's "+routeHeader+" header says it")
		return
	}
	day := time.Now()
	if at, err := strconv.ParseInt(q.Get("at"), 10, 64); err == nil && at > 0 {
		day = time.Unix(at, 0)
	}
	route, ok := s.trace.byID(id)
	if !ok {
		route, ok = HistoryRoute(id, day)
	}
	if !ok || held != "" && route.CallerKey != held {
		writeError(w, provider.Chat, http.StatusNotFound, "no route "+strconv.FormatInt(id, 10)+" here: it is no longer in the trace or the history")
		return
	}
	writeJSON(w, 200, map[string]any{"route": toldRoute(route, held != "")})
}

// byID is a copy of the route id in the trace.
func (t *trace) byID(id int64) (Route, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := len(t.routes) - 1; i >= 0; i-- {
		if r := t.routes[i]; r.ID == id {
			c := *r
			c.Order = append([]Weighed{}, r.Order...)
			c.Left = append([]Weighed(nil), r.Left...)
			c.Tries = append([]Try{}, r.Tries...)
			return c, true
		}
	}
	return Route{}, false
}

// sessionLatest is a copy of session's latest route, and its seq; with
// wait, it waits up to that long for it to change past after. With only
// set, the routes of the requests made with that gateway key alone.
func (t *trace) sessionLatest(ctx context.Context, session, only string, after int64, wait time.Duration) (int64, *Route) {
	deadline := time.NewTimer(max(wait, 0))
	defer deadline.Stop()
	for {
		t.mu.Lock()
		var seq int64
		var found *Route
		for i := len(t.routes) - 1; i >= 0; i-- {
			if r := t.routes[i]; r.Session == session && (only == "" || r.CallerKey == only) {
				c := *r
				c.Order = append([]Weighed{}, r.Order...) // [] for none: the GUI reads it as a list
				c.Left = append([]Weighed(nil), r.Left...)
				c.Tries = append([]Try{}, r.Tries...)
				seq, found = r.Seq, &c
				break
			}
		}
		// after past the trace's count: the gateway started over since
		if wait <= 0 || seq > after || t.seq < after {
			t.mu.Unlock()
			return seq, found
		}
		if t.wake == nil {
			t.wake = make(chan struct{})
		}
		wake := t.wake
		t.mu.Unlock()
		select {
		case <-wake:
		case <-deadline.C:
			return seq, found
		case <-ctx.Done():
			return seq, found
		}
	}
}
