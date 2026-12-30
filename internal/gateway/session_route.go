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
	ID          int64            `json:"id"`
	Time        time.Time        `json:"time"`
	Kind        string           `json:"kind,omitempty"`         // a side call's: a title, a subagent…
	Asked       string           `json:"asked"`                  // the model as the agent asked
	AskedEffort string           `json:"asked_effort,omitempty"` // the reasoning it asked for
	AskedTier   string           `json:"asked_tier,omitempty"`   // the service tier it asked for
	Group       string           `json:"group,omitempty"`        // the routing group's id, when it asked one
	GroupName   string           `json:"group_name,omitempty"`   // and its name
	Routing     string           `json:"routing,omitempty"`      // how the group, or else the provider first in its order, routes (Weighed.Routing)
	Rule        *RuleHit         `json:"rule,omitempty"`         // the group's rules, as the Routing page has them
	Dynamic     *DynamicDecision `json:"dynamic,omitempty"`      // dynamic routing decision, when the group routes dynamically
	Nested      []NestedRule     `json:"nested,omitempty"`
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
	// Where the time to the vendor went, as a usage record tells it: Sent
	// to the answering try's request being written, and of it Queued
	// waiting for a slot, Retried in tries that failed first, Own
	// magpie's, and of that Masking
	Sent    int64 `json:"sent_ms,omitempty"`
	Queued  int64 `json:"queued_ms,omitempty"`
	Retried int64 `json:"retried_ms,omitempty"`
	Own     int64 `json:"own_ms,omitempty"`
	Masking int64 `json:"masking_ms,omitempty"`
	// Affinity: whether the conversation stayed where it was
	Affinity *RouteKept `json:"affinity,omitempty"`
	// Order is every account, key or provider it was to be tried on, in
	// that order, and Left those left out, with why (route_seats.go): told
	// of a route asked for by its id, a session's being followed as it goes
	Order []RouteSeat `json:"order,omitempty"`
	Left  []RouteSeat `json:"left,omitempty"`
}

// RouteTry is one member trying the request: each failed one was fallen
// over from.
type RouteTry struct {
	Model string `json:"model"` // provider/model
	// Name: its provider's name; Who: the account, or the key's name or
	// its masked self, as Weighed.Who, never told a held key (heldKey);
	// Kind: "account", "key" or "provider"
	Name string `json:"name,omitempty"`
	Who  string `json:"who,omitempty"`
	Kind string `json:"kind,omitempty"`
	// Account: that account or key as it is pinned (RouteSeat.Account)
	Account string `json:"account,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// Wire: the model id it went out to the vendor under, when that is
	// another than Model's (Try.Wire)
	Wire string `json:"wire,omitempty"`
	// Tier: the service tier it went out at; TierServed: the one its
	// reply said it ran at
	Tier       string `json:"tier,omitempty"`
	TierServed string `json:"tier_served,omitempty"`
	Done       bool   `json:"done"`
	Status     int    `json:"status,omitempty"`
	Fail       string `json:"fail,omitempty"` // why it failed, as the trace tells it
	Error      string `json:"error,omitempty"`
	Millis     int64  `json:"ms,omitempty"`
	TTFT       int64  `json:"ttft_ms,omitempty"`
	// Rest: how long it sits out for that failure, when it does
	Rest *RouteRest `json:"rest,omitempty"`
}

func sessionRouteOf(r Route) SessionRoute {
	r = r.NamedLevels()
	out := SessionRoute{ID: r.ID, Time: r.Time, Kind: r.Kind, Asked: r.Model, AskedEffort: r.Effort, AskedTier: r.Tier, Rule: r.Rule, Dynamic: r.Dynamic, Nested: r.Nested,
		Served: r.Served, Tries: []RouteTry{}, Done: r.Done, Status: r.Status, Error: r.Error, Millis: r.Millis, TTFT: r.TTFT,
		Sent: r.Sent, Queued: r.Queued, Retried: r.Retried, Own: r.Own, Masking: r.Masking}
	if a := r.Affinity; a != nil {
		out.Affinity = &RouteKept{Mode: a.Mode, Kept: a.Kept, Why: a.Why}
	}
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
		out.Tries = append(out.Tries, RouteTry{Model: model, Name: w.Name, Who: w.Who, Kind: w.Kind, Account: seatPin(w), Effort: t.Effort, Wire: t.Wire, Tier: t.Tier, TierServed: t.TierServed,
			Done: t.Done, Status: t.Status, Fail: t.Fail, Error: t.Error, Millis: t.Millis, TTFT: t.TTFT, Rest: routeRest(t.Rest)})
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
		out["route"] = toldRoute(*route, held != "", askedRedacted(r))
	}
	writeJSON(w, 200, out)
}

// toldRoute is r as a caller is told it: a key held to a budget, models
// or accounts is told nothing of this magpie's accounts (heldRefused), so
// not who each try went to, how long that one rests or what its vendor said
// of it. redact is a caller's own wish to have names and secrets left out.
func toldRoute(r Route, held, redact bool) SessionRoute {
	out := sessionRouteOf(r)
	if held {
		for i := range out.Tries {
			t := &out.Tries[i]
			t.Who, t.Account, t.Error, t.Rest = "", "", "", nil
		}
	}
	if redact {
		out = out.redacted()
	}
	return out
}

// routeByID answers GET /v1/magpie/route?id=<route id>[&at=<unix
// seconds>][&redact=1]: that route, live from the trace or else from the
// history, with everything it was weighed on; 404 when neither has it. at
// is when it was, where the caller knows: that day and the days beside it
// are looked in first, then those its id points to (routeDays). A held key
// is told only a route of its own requests, and not what it was weighed on.
func (s *Server) routeByID(w http.ResponseWriter, r *http.Request, held string) {
	q := r.URL.Query()
	id, err := strconv.ParseInt(q.Get("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, provider.Chat, http.StatusBadRequest, "name the route: ?id=<its id>, as a request's route_id (/v1/magpie/usage/requests) or a reply's "+routeHeader+" header says it")
		return
	}
	w.Header().Set(routeHeader, strconv.FormatInt(id, 10)) // RouteAnswered
	route, ok := s.trace.byID(id)
	if at, err := strconv.ParseInt(q.Get("at"), 10, 64); !ok && err == nil && at > 0 {
		route, ok = HistoryRoute(id, time.Unix(at, 0))
	}
	if !ok {
		route, ok = historyRouteIn(id, routeDays(id))
	}
	if !ok || held != "" && route.CallerKey != held {
		writeError(w, provider.Chat, http.StatusNotFound, "no route "+strconv.FormatInt(id, 10)+" here: it is no longer in the trace or the history")
		return
	}
	out := toldRoute(route, held != "", false)
	if held == "" {
		out.Order, out.Left = routeSeats(route)
	}
	if askedRedacted(r) {
		out = out.redacted()
	}
	writeJSON(w, 200, map[string]any{"route": out})
}

// RouteAnswered is whether res, to ?id=<id>, is routeByID's own answer, a
// 404 of its too: not another program's page, and not an older magpie's.
// One before v0.1.7293 takes id, but not redact, so it names accounts and
// gives a vendor's words as they came to a caller who asked for neither,
// and it looks no further back than the day before: its answer has no such
// header.
func RouteAnswered(res *http.Response, id int64) bool {
	return res.Header.Get(routeHeader) == strconv.FormatInt(id, 10)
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
