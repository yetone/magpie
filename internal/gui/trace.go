package gui

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/capre"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// traceJSON is the gateway's routing trace since the page last asked.
type traceJSON struct {
	gateway.TraceState
	Mine   bool        `json:"mine"` // the trace here is live: this magpie serves the gateway, or this console reads the magpie that does (#2606)
	Now    time.Time   `json:"now"`
	Routes []routeJSON `json:"routes"`
	// Owners is the sessions' listing the routes were named by (routeConvs'
	// gen): a page that sends back another one is sent every route kept,
	// named by this one
	Owners int `json:"owners"`
}

type routeJSON struct {
	gateway.Route
	SessionTitle string  `json:"sessionTitle,omitempty"`
	Cost         float64 `json:"cost"`
	Priced       bool    `json:"priced"`
	Unpriced     int     `json:"unpriced"`
	// Alone is what the same calls would have cost on the priciest member
	// of the routing group it asked for (routeAlone): the stage floats up
	// what the route saved when it is more than Cost. 0 for a route of no
	// such group, or one not priced whole
	Alone float64 `json:"alone,omitempty"`
}

// Name polling reuses the history evidence already loaded by this view. Never
// reread a day's routing log every 15 seconds just to notice a title write.
var titleHistory struct {
	sync.Mutex
	days map[string][]gateway.Route
}

func rememberTitleHistory(day string, rows []gateway.Route) {
	if day == "" {
		return
	}
	evidence := make([]gateway.Route, 0, len(rows))
	for _, r := range rows {
		if r.Agent != "codex" || (r.TitleLink == nil && r.ParentSession == "") {
			continue
		}
		failed := ""
		if r.Error != "" {
			failed = "failed"
		}
		evidence = append(evidence, gateway.Route{ID: r.ID, Agent: r.Agent, Session: r.Session,
			ParentSession: r.ParentSession, Kind: r.Kind, Time: r.Time, Millis: r.Millis,
			Done: r.Done, Status: r.Status, Error: failed, TitleLink: r.TitleLink})
	}
	titleHistory.Lock()
	defer titleHistory.Unlock()
	if titleHistory.days == nil {
		titleHistory.days = map[string][]gateway.Route{}
	}
	if _, exists := titleHistory.days[day]; !exists && len(titleHistory.days) >= 4 {
		for key := range titleHistory.days {
			delete(titleHistory.days, key)
			break
		}
	}
	titleHistory.days[day] = evidence
}

func recalledTitleHistory(day string) []gateway.Route {
	titleHistory.Lock()
	defer titleHistory.Unlock()
	return titleHistory.days[day] // immutable after publication
}

func pricedRoutes(routes []gateway.Route) []routeJSON {
	gw := served.Load()
	if gw == nil {
		gw = &gateway.Server{}
	}
	routes = gw.ResolveTitleParents(routes)
	out := make([]routeJSON, 0, len(routes))
	// when the settings can't be read, no route is priced (unknown), never
	// at the defaults' prices, which leave out any price the user set. The
	// pricer reads them itself: it is in usage's ledger.go, which
	// requests-v1.bin's key hashes (rowSource)
	var priceOf func([]usage.Record) usage.Totals
	_, unread := settings.SharedChecked()
	if unread == nil {
		priceOf = usage.NewPricer()
	}
	ids := make([]string, 0, len(routes))
	for _, r := range routes {
		if r.Agent == "codex" {
			id := r.Session
			if r.ParentSession != "" {
				id = r.ParentSession
			}
			ids = append(ids, id)
		}
	}
	titles := sessions.CodexNames(ids)
	var loose []string
	need, now := false, time.Now()
	for _, r := range routes {
		need = need || looseRoute(r)
		loose = append(loose, looseKeys(r, now)...)
	}
	owners := routeSessions(need, loose)
	pub := publicRefs()
	// the agent each is drawn under: a client the user counts as an agent
	// on the Usage page (Count as an agent…) is that agent here too, by the
	// same reader. Set last: the titles and owners above go by the
	// client's own name, as the gateway does
	reported := usage.ReportingAs()
	for _, r := range routes {
		r = publicRoute(r, pub)
		if looseRoute(r) {
			if id := ownerOfRoute(r, owners); id != "" {
				r.Session = id
			}
		}
		r.LastConvs = nil // the page names no session by them
		r.Usage = cacheCounted(r.Usage)
		recs := make([]usage.Record, len(r.Usage))
		for i, u := range r.Usage {
			recs[i] = u.PricingRecord(r.Time)
		}
		sum := usage.Totals{Calls: len(recs), Unpriced: len(recs)}
		if unread == nil {
			sum = priceOf(recs)
		}
		// Old history and calls without token counts stay unknown, not free.
		priced := sum.Calls > sum.Unpriced && sum.Input+sum.Output > 0
		name := ""
		if r.Agent == "codex" {
			id := r.Session
			if r.ParentSession != "" {
				id = r.ParentSession
			}
			name = titles[id]
		}
		alone := 0.0
		if priced {
			alone = routeAlone(r.Model, recs, sum.Unpriced)
		}
		r.Agent = reported(r.Agent)
		out = append(out, routeJSON{Route: r, SessionTitle: name, Cost: sum.Cost, Priced: priced, Unpriced: sum.Unpriced, Alone: alone})
	}
	return out
}

// convAgents are the agents whose own session files say which of the
// gateway's reply and conversation ids are theirs (sessions' ResponseIDs
// and Convs): dsh's, whose chat-completions and messages routes send no
// session id (changqiu4890 on Discord: Routing put every dsh request under
// "No session ID"), and Dim's, which sends none either (its first prompt,
// sessions.DimConv; quentin_hsu on X: no title where OpenCode's had one).
var convAgents = map[string]bool{"dsh": true, "dim": true}

// looseKeys are the agent and ids (ownerKey's) a route of such an agent
// that names no session is to be found by, and whose absence from the
// listing means it is behind: its conversation's, and its reply's while
// dsh may still be writing the reply down — up to convsKept after the
// route ended. A reply dsh keeps no id of (a title call's, a refusal's)
// is never listed, and the page polls every second or two: past that it
// would list every agent's sessions again each convsFresh. None for any
// other route.
func looseKeys(r gateway.Route, now time.Time) []string {
	if !looseRoute(r) {
		return nil
	}
	var out []string
	if r.ResponseID != "" && r.Done && now.Sub(r.Time.Add(time.Duration(r.Millis)*time.Millisecond)) < convsKept {
		out = append(out, ownerKey(r.Agent, ownerResponse, r.ResponseID))
	}
	if r.Conv != "" {
		out = append(out, ownerKey(r.Agent, ownerConv, r.Conv))
	}
	// the messages its turn carried, while it is still answering: a
	// session's file gains them before the request goes out, and a listing
	// read before that has no key to name it by (Route.LastConvs). Only
	// for convsKept from its start, as a reply's: a message no file keeps
	// as sent (an image, a rewritten one) would list every agent's
	// sessions again each convsFresh for as long as it answers
	if !r.Done && now.Sub(r.Time) < convsKept {
		for _, c := range r.LastConvs {
			out = append(out, ownerKey(r.Agent, ownerLast, c))
		}
	}
	return out
}

// looseRoute says r is a route of such an agent that names no session.
func looseRoute(r gateway.Route) bool {
	return r.Session == "" && r.ParentSession == "" && convAgents[r.Agent] && (r.ResponseID != "" || r.Conv != "")
}

// sessionConvs are the conversations a session's requests are found by in
// the history: conv, that of the request the page asked from, and, for an
// agent whose requests name no session (convAgents), every one its session
// files list as this session's. A session of any other agent is found by
// its id alone: the same words opening another are no part of it.
func sessionConvs(ask gateway.SessionAsk, conv string) []string {
	var out []string
	if ask.Session == "" {
		return []string{conv}
	}
	for agent := range convAgents {
		if ask.Agent != nil && !ask.Agent(agent) {
			continue
		}
		if conv != "" && !slices.Contains(out, conv) {
			out = append(out, conv)
		}
		opened := ownerKey(agent, ownerConv, "")
		for k, id := range routeSessions(true, nil) {
			if c, ok := strings.CutPrefix(k, opened); ok && id == ask.Session && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// routeConvs is routeOwners of the sessions listed, for every trace the
// Routing page polls: listing the sessions reads every agent's folder, so
// it is made again only when it is convsKept old, or convsFresh old and a
// route's id isn't in it (a reply or a session begun since).
//
// It is made in the background, never in the page's request: a first
// listing reads every session file changed since magpie last did, and
// after an upgrade that reads them again (minutes over a large history),
// under the lock every other reader of sessions waits on. The Routing
// page waited for it with nothing drawn (yyhhyyyyyy on X: Routing stuck
// on its first frame once a Dim route was in the trace, from 0.1.5263).
// A trace waits convsWait for it; past that its routes go out with the
// owners already known, and the page is told the listing changed (gen)
// to ask for its routes again, named.
var routeConvs struct {
	sync.Mutex
	at     time.Time
	of     map[string]string // replaced, never changed: read outside the lock
	gen    int               // counts each change of of
	listed chan struct{}     // closed when the listing under way is in; nil when none is
}

var convsFresh, convsKept = 2 * time.Second, time.Minute

// convsWait is how long a trace waits for a listing under way before its
// routes go out without it.
var convsWait = time.Second

// listForOwners lists the sessions routeOwners reads (a test's to hold).
var listForOwners = func() []sessions.Session { return sessions.List(0) }

// routeSessions is routeOwners for the routes of a page that has a route
// that names no session (need), nil for one with none, so it lists
// nothing; keys are looseKeys'.
func routeSessions(need bool, keys []string) map[string]string {
	if !need {
		return nil
	}
	routeConvs.Lock()
	age := time.Since(routeConvs.at)
	stale := routeConvs.of == nil || age >= convsKept
	if !stale && age >= convsFresh {
		for _, k := range keys {
			if _, ok := routeConvs.of[k]; !ok {
				stale = true
				break
			}
		}
	}
	listed := routeConvs.listed
	if stale && listed == nil {
		listed = make(chan struct{})
		routeConvs.listed = listed
		go listOwners(listed)
	}
	of := routeConvs.of
	routeConvs.Unlock()
	if !stale {
		return of
	}
	wait := time.NewTimer(convsWait)
	defer wait.Stop()
	select {
	case <-listed:
	case <-wait.C:
		return of
	}
	routeConvs.Lock()
	defer routeConvs.Unlock()
	return routeConvs.of
}

// listOwners makes routeConvs again, and closes listed once it is in.
func listOwners(listed chan struct{}) {
	of := routeOwners(listForOwners())
	routeConvs.Lock()
	if !maps.Equal(of, routeConvs.of) {
		routeConvs.gen++
	}
	routeConvs.of, routeConvs.at = of, time.Now()
	routeConvs.listed = nil
	routeConvs.Unlock()
	close(listed)
}

// convsGen is routeConvs' gen, and the listing under way if one is (nil
// if none).
func convsGen() (int, chan struct{}) {
	routeConvs.Lock()
	defer routeConvs.Unlock()
	return routeConvs.gen, routeConvs.listed
}

// cacheCounted marks the usage of a vendor that counts no cache as such,
// kept before its plugin said so (usage.CountsNoCache): its hit rate is
// none rather than 0% (#3464). us is copied before it is changed.
func cacheCounted(us []gateway.RouteUsage) []gateway.RouteUsage {
	var out []gateway.RouteUsage
	for i, u := range us {
		if u.CacheUnknown || !cacheNotCounted(u) {
			continue
		}
		if out == nil {
			out = slices.Clone(us)
		}
		out[i].CacheUnknown = true
	}
	if out == nil {
		return us
	}
	return out
}

// cacheNotCounted is whether u's vendor counted no cache for it: it said
// so, or none was recorded and it never does, or u's model only decides,
// which has none (usage.Uncached).
func cacheNotCounted(u gateway.RouteUsage) bool {
	return u.CacheUnknown || u.CacheRead+u.CacheWrite == 0 && (usage.CountsNoCache(u.Provider) || usage.Uncached("", u.Model))
}

// publicRefs is provider.PublicRef, each ref looked up once: a page of
// routes names a few models many times over.
func publicRefs() func(string) string {
	seen := map[string]string{}
	return func(ref string) string {
		if ref == "" {
			return ref
		}
		out, ok := seen[ref]
		if !ok {
			out = provider.PublicRef(ref)
			seen[ref] = out
		}
		return out
	}
}

// publicRoute is r as the Routing page names it: a group magpie found by
// the id agents pick it by, auto/<model>, wherever r names one — the
// model asked for, the request a search or an image was for, a subagent's
// pick, the group and the groups in it (未寒 on Discord: the live view
// still said group/auto-<model>). The gateway keeps group/auto-<slug> in
// the trace and its history (provider.CanonicalRef); r's own pointers are
// the trace's, so what changes is copied first. Its levels are by their
// names too (gateway.Route.NamedLevels).
func publicRoute(r gateway.Route, pub func(string) string) gateway.Route {
	r = r.NamedLevels()
	r.Model = pub(r.Model)
	if r.For != nil {
		f := *r.For
		f.Model = pub(f.Model)
		r.For = &f
	}
	if r.Subagent != nil {
		s := *r.Subagent
		s.Asked, s.To = pub(s.Asked), pub(s.To)
		r.Subagent = &s
	}
	if g := r.Group; g != nil {
		c := *g
		if c.Ref == "" { // history written before the trace kept it
			c.Ref = pub(provider.GroupPrefix + c.ID)
		}
		c.Subs = slices.Clone(c.Subs)
		for i, sub := range c.Subs {
			if sub.Ref == "" {
				c.Subs[i].Ref = pub(provider.GroupPrefix + sub.ID)
			}
		}
		r.Group = &c
	}
	return r
}

// mainView is the tab the window is asked to open on, as the page's view
// parameter: the Routing page on one request (req, its id) when the tray
// panel's Routing tab asks for it, Masking on one request's record (key)
// when a masked call's badge there does, or the Usage page's Requests on one
// provider or agent when its Usage tab does, its Overview (the allowances)
// when a menu-bar cell's click does, or Plugins' Discover, looking for what
// the panel's add sheet found nothing by (q), when its More in Plugins
// does. Anything but an id, a name of the kind a provider or an agent has,
// or a line of text to look for, is dropped.
func mainView(q url.Values) string {
	view := q.Get("view")
	switch view {
	case "plugins":
		// q, even empty, says Discover: without it the page opens on the
		// tab visited last (#3579)
		if f, ok := q["q"]; ok {
			s := ""
			if mainFind.MatchString(f[0]) {
				s = f[0]
			}
			view += "&q=" + url.QueryEscape(s)
		}
	case "providers":
		// the panel's agent model list opening a provider it names as
		// left out (agentleft.js): the window opens on its editor
		if id := q.Get("edit"); id != "" && mainName.MatchString(id) {
			view += "&edit=" + url.QueryEscape(id)
		}
	case "gateway":
		if q.Get("connect") == "1" {
			view += "&connect=1"
		}
	case "routing":
		if id, err := strconv.ParseInt(q.Get("req"), 10, 64); err == nil && id > 0 {
			view += "&req=" + strconv.FormatInt(id, 10)
		}
	case "masking":
		if key, err := strconv.ParseInt(q.Get("key"), 10, 64); err == nil && key > 0 {
			view += "&key=" + strconv.FormatInt(key, 10)
		}
	case "usage":
		if tab := q.Get("tab"); tab == "requests" || tab == "usage" {
			view += "&tab=" + tab
		}
		if q.Get("tab") == "usage" && q.Get("recap") == "1" {
			view += "&recap=1"
		}
		if card := q.Get("card"); q.Get("tab") == "usage" && card != "" {
			view += "&card=" + url.QueryEscape(card)
		}
		for _, k := range []string{"provider", "agent"} {
			if v := q.Get(k); mainName.MatchString(v) {
				view += "&" + k + "=" + url.QueryEscape(v)
			}
		}
	}
	// the panel's picker making a routing group of a model kept for groups
	// and in none: the window opens on a new group of it, on the Routing
	// groups page (routing, from a build before it, still does)
	if m := q.Get("newgroup"); (view == "routing" || view == "groups") && m != "" {
		view += "&newgroup=" + url.QueryEscape(m)
	}
	return view
}

// mainName is the id of a provider or an agent.
var mainName = capre.MustCompile(`^[A-Za-z0-9._@:/ -]+$`, 80)

// mainFind is a line of text to look for, as a search field holds one.
var mainFind = capre.MustCompile(`^[^\x00-\x1f\x7f]*$`, 100)

// mainURL is the window's page for a view as mainView gives it, the
// request's id kept as its own parameter (the panel's link to one request,
// which escaping the whole of it lost).
func mainURL(view, query string) string { return "/?view=" + view + query }

// argView is a tab named on the command line (`magpie gui settings`, a
// restart to update) as ShowMain takes it: a name, never parameters.
func argView(s string) string { return url.QueryEscape(s) }

// quotaView opens the Usage overview at a provider/account card, at
// the period of one of magpie's own totals (trayTotal), or a spend cap's
// provider in its editor (traySpend). Invalid provider
// names fall back to the overview without a target.
func quotaView(id string) string {
	view := "usage&tab=usage"
	if p, ok := trayTotalPeriod(id); ok {
		// magpie's own total: the Requests tab at its period, which sums
		// what the total does (trayTotalSum)
		return "usage&tab=requests&period=" + string(p)
	}
	if c, ok := strings.CutPrefix(id, traySpend); ok {
		// a spend cap or a budget: the provider's editor, where it is set
		if pid, _, _ := strings.Cut(c, "|"); mainName.MatchString(pid) {
			return "providers&edit=" + url.QueryEscape(pid)
		}
		return view
	}
	provider, _, hasAccount := strings.Cut(id, "|")
	if mainName.MatchString(provider) {
		view += "&provider=" + url.QueryEscape(provider)
		if hasAccount {
			view += "&card=" + url.QueryEscape(id)
		}
	}
	return view
}

// Alma's subagents send the thread's id followed by :subagent: and a
// UUID. The thread, not the request id, is what Alma lists (#11166).
var almaSubagent = lazyre.New(`^(alma:[^:\s]+):subagent:(?i:[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)

// routingTitles looks up the parents in the same pass, but only Routing
// borrows their titles. A child's own title or recorded prompt wins.
func routingTitles(keys []string) map[string]string {
	lookup := slices.Clip(keys)
	parents := map[string]string{}
	for _, k := range keys {
		if m := almaSubagent.FindStringSubmatch(k); m != nil {
			parents[k] = m[1]
			lookup = append(lookup, m[1])
		}
	}
	local := sessions.Titles(lookup)
	if len(parents) == 0 {
		return withGatewayTitles(local, keys)
	}
	// Only the requested keys go back. A prompt recorded for the parent
	// isn't a title from Alma, even when the page asks for both.
	out := map[string]string{}
	for _, k := range keys {
		if name := local[k]; name != "" {
			out[k] = name
		}
	}
	withGatewayTitles(out, keys)
	for k, p := range parents {
		if name := local[p]; name != "" && out[k] == "" {
			out[k] = name
		}
	}
	return out
}

// withGatewayTitles fills in, for each agent:id key the agent's own files
// left without a title, the first words its user said through the gateway,
// as the Sessions page heads a session it knows only from there
// (flandern1211_58540 on Discord: Routing named a session by its folder and
// id). Nothing is read that the Sessions page doesn't show already.
func withGatewayTitles(out map[string]string, keys []string) map[string]string {
	var title func(agent, id string) string
	for _, k := range keys {
		agent, id, ok := strings.Cut(k, ":")
		if !ok || id == "" || out[k] != "" {
			continue
		}
		if title == nil {
			title = sessions.GatewayTitler()
		}
		// recorded under the agent its User-Agent named, as a route's
		// agent may not have been
		name := title(agent, id)
		if name == "" {
			if a := usage.AgentOf(agent); a != agent {
				name = title(a, id)
			}
		}
		if name != "" {
			out[k] = name
		}
	}
	return out
}

// codexReadableTitles is each Codex thread's name from Codex's index or
// Orca's store (CodexNames), else the title its own files give (its first
// prompt, as the Sessions page heads it), else the first words recorded
// through the gateway: a thread never named was headed by its folder and
// id alone.
func codexReadableTitles(ids []string) map[string]string {
	out := sessions.CodexNames(ids)
	var keys []string
	for _, id := range ids {
		if id != "" && out[id] == "" {
			keys = append(keys, "codex:"+id)
		}
	}
	if len(keys) == 0 {
		return out
	}
	for k, name := range withGatewayTitles(sessions.Titles(keys), keys) {
		if name != "" {
			out[strings.TrimPrefix(k, "codex:")] = name
		}
	}
	return out
}

// traceRoutes serves the routing trace for the Gateway view to play: it
// waits up to 25 s for something to change after the seq it is given, so
// the page hears of a request as it happens.
func traceRoutes(mux *http.ServeMux) {
	// Names can arrive or change after a route finishes, independently of the
	// trace sequence. Read only the IDs the page currently lists.
	mux.HandleFunc("POST /api/gateway/session-titles", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs      []string `json:"ids"`
			Groups   bool     `json:"groups"`
			RouteIDs []int64  `json:"routeIds"`
			Day      string   `json:"day"`
			// Sessions are other agents' sessions as agent:id, named
			// from their own files (sessions.Titles) rather than Codex's
			// index (#1293)
			Sessions []string `json:"sessions"`
		}
		r.Body = http.MaxBytesReader(rw, r.Body, 256<<10)
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.IDs) > 2000 || len(in.RouteIDs) > 2000 || len(in.Sessions) > 2000 {
			http.Error(rw, "invalid session IDs", http.StatusBadRequest)
			return
		}
		if len(in.Sessions) > 0 && len(in.IDs) == 0 {
			writeJSON(rw, map[string]any{"titles": routingTitles(in.Sessions)})
			return
		}
		if !in.Groups {
			writeJSON(rw, sessions.CodexNames(in.IDs))
			return
		}
		var rows []gateway.Route
		gw := served.Load()
		if in.Day != "" {
			if _, err := time.Parse("2006-01-02", in.Day); err != nil {
				http.Error(rw, "invalid route day", http.StatusBadRequest)
				return
			}
			rows = recalledTitleHistory(in.Day)
		} else if gw != nil {
			rows = gw.Trace(r.Context(), 0, 0).Routes
		}
		if gw == nil {
			gw = &gateway.Server{}
		}
		rows = gw.ResolveTitleParents(rows)
		wanted := make(map[int64]bool, len(in.RouteIDs))
		for _, id := range in.RouteIDs {
			wanted[id] = true
		}
		parents := map[int64]string{}
		matched := map[int64]bool{}
		for _, row := range rows {
			if !wanted[row.ID] || row.Agent != "codex" {
				continue
			}
			parents[row.ID], matched[row.ID] = row.ParentSession, row.ParentMatched
			if row.ParentSession != "" {
				in.IDs = append(in.IDs, row.ParentSession)
			}
		}
		writeJSON(rw, map[string]any{"names": codexReadableTitles(in.IDs), "parents": parents, "matched": matched,
			"resetInferred": in.Day != "" && rows == nil})
	})
	mux.HandleFunc("GET /api/gateway/route", func(rw http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(rw, "invalid route id", http.StatusBadRequest)
			return
		}
		if gw := served.Load(); gw != nil {
			for _, route := range gw.Trace(r.Context(), 0, 0).Routes {
				if route.ID == id {
					writeJSON(rw, pricedRoutes([]gateway.Route{route})[0])
					return
				}
			}
		}
		day, err := time.Parse("2006-01-02", r.URL.Query().Get("day"))
		if err != nil {
			http.Error(rw, "invalid route day", http.StatusBadRequest)
			return
		}
		if route, ok := gateway.HistoryRoute(id, day); ok {
			writeJSON(rw, pricedRoutes([]gateway.Route{route})[0])
			return
		}
		http.Error(rw, "route history is no longer available", http.StatusNotFound)
	})
	// every request of one session, from the days kept and the trace, for
	// the Routing page's model trace: which model had it when, and why it
	// moved. Each comes without its group's hundreds of members
	// (gateway.SessionRoutes); GET /api/gateway/route has one of them whole
	mux.HandleFunc("GET /api/gateway/session-trace", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ask, conv := gateway.SessionAsk{Session: q.Get("session")}, q.Get("conv")
		if ask.Session == "" && conv == "" {
			http.Error(rw, "no session named", http.StatusBadRequest)
			return
		}
		if want := q.Get("agent"); want != "" {
			// the page has an agent by the name it is counted under
			// (pricedRoutes), the history by the client's own
			as := usage.ReportingAs()
			ask.Agent = func(name string) bool { return name == want || as(name) == want }
		}
		ask.Convs = sessionConvs(ask, conv)
		var live []gateway.Route
		if gw := served.Load(); gw != nil {
			live = gw.Trace(r.Context(), 0, 0).Routes
		} else if st, ok := gateway.OwnerTrace(r.Context(), 0, 0); ok {
			live = st.Routes
		}
		found, cut := gateway.SessionRoutes(ask, live, gateway.SessionMax)
		routes := pricedRoutes(found)
		if ask.Session != "" && len(ask.Convs) > 0 {
			// a fork's requests open as its source's do: what is named
			// another session's by its reply is that one's
			routes = slices.DeleteFunc(routes, func(r routeJSON) bool {
				return r.Session != "" && r.Session != ask.Session && r.ParentSession != ask.Session
			})
		}
		writeJSON(rw, map[string]any{"routes": routes, "cut": cut})
	})
	// the routing behind a try a Remote magpie answered, asked of that
	// magpie by the route id its reply named, with the key the try went
	// with (provider.AskRemoteRoute; enocxzlw on X): an error says why it
	// can't be read, never an empty route
	mux.HandleFunc("GET /api/gateway/remote-route", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := strconv.ParseInt(q.Get("route"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(rw, "invalid route id", http.StatusBadRequest)
			return
		}
		p, err := provider.Find(q.Get("provider"))
		if err != nil || p == nil || !p.IsRemoteMagpie() {
			http.Error(rw, "no such remote magpie", http.StatusNotFound)
			return
		}
		var at time.Time
		if ms, err := strconv.ParseInt(q.Get("at"), 10, 64); err == nil && ms > 0 {
			at = time.UnixMilli(ms)
		}
		route, err := provider.AskRemoteRoute(r.Context(), *p, q.Get("key"), id, at)
		if err != nil {
			writeJSON(rw, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(rw, map[string]any{"route": route})
	})
	// a Remote magpie's routing group, for the stage to hang under its
	// leaf (provider.RemotePlan, kept a while; enocxzlw on X): an error
	// says it is unknown, and the leaf is drawn as it was
	mux.HandleFunc("GET /api/gateway/remote-plan", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		model := strings.TrimSpace(q.Get("model"))
		if model == "" || len(model) > 512 {
			http.Error(rw, "invalid model", http.StatusBadRequest)
			return
		}
		p, err := provider.Find(q.Get("provider"))
		if err != nil || p == nil || !p.IsRemoteMagpie() {
			http.Error(rw, "no such remote magpie", http.StatusNotFound)
			return
		}
		plan, err := provider.RemotePlan(r.Context(), *p, q.Get("key"), model, q.Get("fresh") == "1")
		if err != nil {
			writeJSON(rw, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(rw, map[string]any{"plan": usageapi.StagePlan(plan)})
	})
	mux.HandleFunc("GET /api/gateway/trace", func(rw http.ResponseWriter, r *http.Request) {
		gw := served.Load()
		out := traceJSON{TraceState: gateway.TraceState{Routes: []gateway.Route{}}, Mine: gw != nil}
		q := r.URL.Query()
		after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
		var wait time.Duration
		if q.Get("wait") != "" {
			wait = 25 * time.Second
		}
		trace := func(ctx context.Context, after int64, wait time.Duration) {
			if gw != nil {
				out.TraceState = gw.Trace(ctx, after, wait)
			} else if st, ok := gateway.OwnerTrace(ctx, after, wait); ok {
				// another magpie on this computer serves the gateway: show the
				// routing it decides here too, live, and let the page name the
				// process that is routing (#2606)
				out.TraceState = st
				out.Mine = true
			}
		}
		// the page's routes were named by another listing of the sessions
		// than the one in now: every route kept is sent again, named by it
		// (the listing came after them, or changed since)
		had, asked := q.Get("owners"), q.Has("owners")
		gen, listed := convsGen()
		if asked && had != strconv.Itoa(gen) {
			after = 0
		}
		ctx := r.Context()
		if wait > 0 && listed != nil && asked {
			// a page waiting hears of the listing as soon as it is in
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			go func() {
				select {
				case <-listed:
					cancel()
				case <-ctx.Done():
				}
			}()
		}
		trace(ctx, after, wait)
		if asked && after != 0 && r.Context().Err() == nil {
			if g, _ := convsGen(); strconv.Itoa(g) != had {
				gen = g
				trace(r.Context(), 0, 0)
			} else if ctx.Err() != nil {
				// woken by a listing that named nothing new: the state as
				// it is, whole (a cut wait's has no lifted rests)
				trace(r.Context(), after, 0)
			}
		}
		out.Now = time.Now()
		out.Owners = gen
		out.Routes = pricedRoutes(out.TraceState.Routes)
		writeJSON(rw, out)
	})
	// the routes of a day gone by, from the history the gateway keeps on
	// disk — read whichever magpie serves the gateway
	mux.HandleFunc("GET /api/gateway/history", func(rw http.ResponseWriter, r *http.Request) {
		day := r.URL.Query().Get("day")
		days, routes, cut := gateway.History(day)
		rememberTitleHistory(day, routes)
		out := map[string]any{"days": days, "routes": pricedRoutes(routes), "cut": cut}
		if day == "" {
			// the live page's accounts and keys say tried and answered of
			// the day the Usage page reads, not of the last few requests
			// the trace still keeps (#3351)
			out["tallies"] = gateway.DayTallies()
			// and which of those providers and accounts there still are
			out["serves"] = servesNow()
		}
		writeJSON(rw, out)
	})
	// the report saved of a request held too long before routing, for its
	// row's Copy Report: the app's log goes only to stderr, which its user
	// can't reach. A magpie serving the gateway for this one (OwnerTrace)
	// saves it in the same folder.
	mux.HandleFunc("GET /api/gateway/held/{name}", func(rw http.ResponseWriter, r *http.Request) {
		text, err := gateway.HeldReport(r.PathValue("name"))
		if err != nil {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(rw).Encode(map[string]string{"error": "This report is no longer kept: magpie keeps the last 5."})
			return
		}
		writeJSON(rw, map[string]string{"text": text})
	})
	// an account's rest lifted by hand: verified with its vendor, say
	mux.HandleFunc("POST /api/gateway/unrest", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Key == "" {
			http.Error(rw, "nothing to lift", http.StatusBadRequest)
			return
		}
		if gw := served.Load(); gw != nil {
			writeJSON(rw, map[string]bool{"lifted": gw.Unrest(in.Key)})
			return
		}
		// the rests shown are another magpie's, the one serving the
		// gateway: lifted there, where requests are routed (mayne_wong on
		// X: Try now answered "nothing to lift", and only a restart let the
		// account be asked again)
		lifted, err := ownerUnrest(r.Context(), in.Key, false)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(rw, map[string]bool{"lifted": lifted})
	})
}

// ownerUnrest asks the magpie serving the gateway to lift a rest.
// Swapped in tests.
var ownerUnrest = gateway.OwnerUnrest

// ownerReconnect asks the magpie serving the gateway to connect anew to
// an MCP server it holds. Swapped in tests.
var ownerReconnect = gateway.OwnerReconnect

// servedProvider is a provider as it is configured now: the name it is
// shown by, the ids it had before it was renamed, and the ids of its
// accounts or keys (Weighed.AccountID).
type servedProvider struct {
	Name     string   `json:"name"`
	Was      []string `json:"was,omitempty"`
	Accounts []string `json:"accounts,omitempty"`
}

// servesNow is every provider there is now, by its id, switched off ones
// included. The day's tallies and the requests the gateway keeps name
// whatever was weighed then: a provider deleted or renamed since, or an
// account removed from one, stayed in the Routing page's Accounts and keys
// all day beside those there are (#5895, cxzlw on Discord). Nil while the
// list can't be read whole: none is then known to be gone.
func servesNow() map[string]servedProvider {
	defer provider.Hold()()
	if provider.ListUnread() {
		return nil
	}
	out := map[string]servedProvider{}
	for _, p := range provider.All() {
		s := servedProvider{Name: p.Shown(), Was: p.Was}
		for _, a := range p.AccountIDs() {
			s.Accounts = append(s.Accounts, a.ID)
		}
		// a sign-in that says no user is in no such list, yet weighed by it
		if id := p.AccountID(); id != "" && !slices.Contains(s.Accounts, id) {
			s.Accounts = append(s.Accounts, id)
		}
		out[p.ID] = s
	}
	return out
}
