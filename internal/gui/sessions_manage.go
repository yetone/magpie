package gui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// The Sessions page: every session of an agent, by folder, to pick up again
// or delete. A delete moves the session's files into magpie's trash, and a
// restore moves them back. Only the reader's Delete forever or Empty trash
// erases what is in the trash; nothing is erased by itself.

type manageAgentJSON struct {
	sessions.AgentCount
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// managedJSON is a session as the Sessions page lists it: its files, and
// what it spent (tokens, cost and models, which the Usage page's list shows
// too, #752) with where magpie's gateway sent its calls
type managedJSON struct {
	sessions.Managed
	Via []usage.Via `json:"via,omitempty"`
	// Keys: the gateway's other "agent|id" keys for it than its own
	// (sessions.GatewayKeys), for the page to find its speed by
	Keys []string `json:"keys,omitempty"`
	// Labels are the user's own labels on it
	Labels []string `json:"labels,omitempty"`
}

// otherKeys are s's gateway keys but its own agent|id.
func otherKeys(s sessions.Session) []string {
	k := sessions.GatewayKeys(s)
	if len(k) < 2 {
		return nil
	}
	return k[1:]
}

// listedGateway are the gateway sessions the session lists show: not those
// deleted here (sessions.DeleteGateway) and not used since.
func listedGateway(gs []usage.GatewayLast) []usage.GatewayLast {
	hidden := sessions.GatewayHidden()
	out := gs[:0:0]
	for _, g := range gs {
		if !hidden(g.Agent, g.ID, g.Last) {
			out = append(out, g)
		}
	}
	return out
}

type trashedJSON struct {
	sessions.Trashed
	Name string `json:"name"`
	Icon string `json:"icon"`
}

func agentLooks() map[string]agent.Look {
	out := map[string]agent.Look{}
	for _, a := range looksAll() {
		out[a.ID] = a
	}
	return out
}

// looksAll are agent.Looks, then the clients the user named
// (namedClients) that no agent there is: what Sessions draws a session's
// agent by.
func looksAll() []agent.Look {
	known := agent.Looks()
	named := namedClients()
	if len(named) == 0 {
		return known
	}
	out := slices.Clone(known)
	for _, n := range named {
		if !slices.ContainsFunc(known, func(a agent.Look) bool { return a.ID == n.ID }) {
			out = append(out, n)
		}
	}
	return out
}

func trashJSON(looks map[string]agent.Look) []trashedJSON {
	out := []trashedJSON{}
	for _, t := range sessions.Trash() {
		j := trashedJSON{Trashed: t, Name: t.Agent, Icon: "generic"}
		if a, ok := looks[t.Agent]; ok {
			j.Name, j.Icon = a.Shared, a.Icon
		}
		j.Cwd = tilde(j.Cwd)
		for i := range j.Items {
			j.Items[i].From = tilde(j.Items[i].From)
		}
		out = append(out, j)
	}
	return out
}

func sessionManageRoutes(mux *http.ServeMux, w Windows) {
	sessionReadsRoutes(mux)
	mux.HandleFunc("POST /api/sessions/relocate-claude", func(rw http.ResponseWriter, r *http.Request) {
		var in sessions.ClaudeRelocation
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 16384)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		out, err := sessions.RelocateClaudeProject(in)
		if err != nil {
			fail(rw, err)
			return
		}
		if out.Backup != "" {
			forgetStats()
		}
		writeJSON(rw, out)
	})
	mux.HandleFunc("POST /api/sessions/recording", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On    bool `json:"on"`
			Clear bool `json:"clear"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1024)).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := sessions.SetGatewayRecording(in.On, in.Clear); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"recording": settings.Shared().GatewayConversations})
	})
	// speeds: each session's output speed now (gateway.Speeds), for the
	// page's curves while it is open. Not under /api/sessions, which
	// holds the session files' warm-up for a page that reads them: this
	// is asked every second and reads none.
	mux.HandleFunc("GET /api/speeds", func(rw http.ResponseWriter, r *http.Request) {
		sp := []gateway.Speed{}
		if gw := served.Load(); gw != nil {
			sp = append(sp, gw.Speeds()...)
		}
		writeJSON(rw, sp)
	})
	// work is what the session ?agent=&id= did, for its details when they
	// are opened: its requests, ?via= of them through magpie (as its row
	// says), and its tool calls by tool.
	mux.HandleFunc("GET /api/sessions/work", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		via, _ := strconv.Atoi(q.Get("via"))
		writeJSON(rw, sessions.WorkOf(q.Get("agent"), q.Get("id"), max(via, 0)))
	})
	// manage is the agents with sessions, and the sessions of ?agent= (the
	// one with the most when none is named; every agent's for
	// sessions.EveryAgent, when two or more have any), newest first,
	// ?limit= of them from ?offset= (every one without a limit), and the
	// trash.
	mux.HandleFunc("GET /api/sessions/manage", func(rw http.ResponseWriter, r *http.Request) {
		// the Codex app's list forgets the threads deleted before it
		// was told of each delete, once a run
		sessions.TidyCodexCatalog()
		defer sessions.OneListing()()
		looks := agentLooks()
		out := struct {
			Agents   []manageAgentJSON `json:"agents"`
			Agent    string            `json:"agent"`
			Sessions []managedJSON     `json:"-"` // written by writeJSONRows
			Terminal bool              `json:"terminal"`
			Trash    []trashedJSON     `json:"trash"`
			TrashDir string            `json:"trashDir"`
			// Home: the home folder, which a folder's row says as ~
			Home      string `json:"home,omitempty"`
			Recording bool   `json:"recording"`
			// Recorded: some gateway conversation text is kept, to delete
			Recorded bool `json:"recorded"`
			// KeepDays and KeepMB: how long and how much of it is kept, as
			// set (0 the default, -1 for ever or no limit), for the
			// recording card's words
			KeepDays int `json:"keepDays"`
			KeepMB   int `json:"keepMB"`
			// Reads: which agents' own sessions magpie may read; the page
			// asks first when nothing is decided (asked false)
			Reads readsJSON `json:"reads"`
			// Total: the agent's rows, of which Sessions are the ?limit=
			// from ?offset= asked (every one when no limit is), newest
			// first; More: there are rows after them
			Total int  `json:"total"`
			More  bool `json:"more,omitempty"`
			// Labels are every label in use, whatever agent's session it
			// is on, to put on another
			Labels []labels.Count `json:"labels,omitempty"`
		}{Reads: readsNow(), Agents: []manageAgentJSON{}, Sessions: []managedJSON{}, Terminal: runtime.GOOS == "darwin" && !isWeb(w),
			Trash: trashJSON(looks), TrashDir: tilde(sessions.TrashDir()), Recorded: sessions.HasGatewayConversations()}
		s := settings.Shared()
		out.Recording, out.KeepDays, out.KeepMB = s.GatewayConversations, s.GatewayKeepDays, s.GatewayKeepMB
		out.Home, _ = os.UserHomeDir()
		marked := sessionLabels()
		out.Labels = marked.Counts()
		q := r.URL.Query()
		want := q.Get("agent")
		gateway := usage.EveryGatewaySession()
		// beside says which of the gateway's sessions are rows of their own:
		// not one deleted here and not used since (sessions.DeleteGateway),
		// nor one that spent nothing, with no file of the agent's here
		// either, which has nothing to show (SpentNothing). One its agent
		// keeps too is counted once, as the agent's; only the agents with
		// gateway sessions, and the one shown, are read (#2776)
		beside := make([]bool, gateway.Len())
		of := map[string]bool{}
		hidden := sessions.GatewayHidden()
		for i := range beside {
			g := gateway.At(i)
			if !g.SpentNothing() && !hidden(g.Agent, g.ID, g.Last) {
				beside[i], of[g.Agent] = true, true
			}
		}
		// one the agent keeps is one of its rows already: by a row's id, or
		// by any other id a request names it by, a subagent's included
		// (sessions.NativeIDs). Counted the same way as the tab of an agent
		// not shown, and as delete tells them apart, so a Pi subagent's
		// calls are no row of their own that delete can't find (lurx98 on
		// X: Pi 8 here, 6 on another tab, and "no such session")
		keeps := func(agent, id string) {
			if i := gateway.Find(agent, id); i >= 0 {
				beside[i] = false
			}
		}
		pick := func(agents []sessions.AgentCount) string {
			counts := map[string]*manageAgentJSON{}
			for _, a := range agents {
				j := manageAgentJSON{AgentCount: a, Name: a.Agent, Icon: "generic"}
				if l, ok := looks[a.Agent]; ok {
					j.Name, j.Icon = l.Shared, l.Icon
				}
				counts[a.Agent] = &j
			}
			for i, own := range beside {
				if !own {
					continue
				}
				agent := gateway.At(i).Agent
				j := counts[agent]
				if j == nil {
					j = &manageAgentJSON{AgentCount: sessions.AgentCount{Agent: agent}, Name: agent, Icon: "generic"}
					if l, ok := looks[agent]; ok {
						j.Name, j.Icon = l.Shared, l.Icon
					}
					counts[agent] = j
				}
				j.Count++
				// what magpie keeps of it can be deleted, whatever the agent
				j.Deletable = true
			}
			for _, j := range counts {
				out.Agents = append(out.Agents, *j)
			}
			sort.Slice(out.Agents, func(i, j int) bool {
				if out.Agents[i].Count != out.Agents[j].Count {
					return out.Agents[i].Count > out.Agents[j].Count
				}
				return out.Agents[i].Agent < out.Agents[j].Agent
			})
			if _, ok := counts[want]; ok || want == sessions.EveryAgent && len(counts) > 1 {
				out.Agent = want
			} else if len(out.Agents) > 0 {
				out.Agent = out.Agents[0].Agent
			}
			return out.Agent
		}
		// Every row is placed by its last activity first, from what is
		// known of it already; only the page of rows asked for (limit and
		// offset) is then made whole: its cost, title, size and where its
		// calls went. Each gateway row's title walked every day folder of
		// the recording store again, and the calls since the oldest
		// session's start were read for all of them: ~12,000 gateway
		// sessions (choco9527 on Discord) held the page for minutes.
		var shown []*usage.GatewaySession // the page's rows; nil for one of the agent's own, in view.Sessions' order
		page := func(rows sessions.ManagedRows) []int {
			for i := range rows.Len() {
				keeps(rows.Agent(i), rows.ID(i))
			}
			every := out.Agent == sessions.EveryAgent
			var more []*usage.GatewaySession
			for i, own := range beside {
				if g := gateway.At(i); own && (every || g.Agent == out.Agent) {
					more = append(more, g)
				}
			}
			// newest first, and rows of one time by id, so each page's
			// boundary falls in the same place on every ask: rows of one
			// time across it are neither given twice nor left out
			// (choco9527, #6541). The agent's own are in that order already
			before := func(last time.Time, id string, g *usage.GatewaySession) int {
				return cmp.Or(g.Last.Compare(last), cmp.Compare(id, g.ID))
			}
			slices.SortFunc(more, func(a, b *usage.GatewaySession) int {
				return cmp.Or(before(a.Last, a.ID, b), cmp.Compare(a.Agent, b.Agent))
			})
			// the agent's tab counts the conversations it lists, every one,
			// not only the page's: a Codex subagent thread whose parent is
			// gone is no row (orphanSubagents), and one drawn under its
			// conversation is part of it (sessions.CountConversations,
			// shangyuan0818 on X)
			for i := range out.Agents {
				if out.Agents[i].Agent == out.Agent {
					out.Agents[i].Count = rows.Conversations() + len(more)
				}
			}
			out.Total = rows.Len() + len(more)
			offset, _ := strconv.Atoi(q.Get("offset"))
			offset = min(max(offset, 0), out.Total)
			end := out.Total
			// a limit past the rows left is all of them: offset+limit
			// would wrap past MaxInt to an end before offset, and the
			// slice's panic ends the app, whose window's requests Wails
			// serves with no recover
			if limit, _ := strconv.Atoi(q.Get("limit")); limit > 0 && limit < end-offset {
				end = offset + limit
			}
			out.More = end < out.Total
			shown = make([]*usage.GatewaySession, 0, end-offset)
			var own []int
			for at, i := 0, 0; at < end; at++ { // i is the next of the agent's own
				var g *usage.GatewaySession
				if m := at - i; m < len(more) && (i == rows.Len() || before(rows.Last(i), rows.ID(i), more[m]) > 0) {
					g = more[m]
				}
				if at >= offset {
					shown = append(shown, g)
					if g == nil {
						own = append(own, i)
					}
				}
				if g == nil {
					i++
				}
			}
			return own
		}
		view := sessions.Manage(sessions.ManageAsk{Native: of, Keeps: keeps, Pick: pick, Page: page})
		if out.Agent != "" {
			var modelEffort map[string][]sessions.ModelEffort
			if effortAsked(r) && (out.Agent == "codex" || out.Agent == sessions.EveryAgent) {
				modelEffort = codexEffortNow(usage.All)
			}
			since := time.Now()
			from := func(start time.Time) {
				if !start.IsZero() && start.Before(since) {
					since = start
				}
			}
			for i := range view.Sessions {
				from(view.Sessions[i].Start)
			}
			for _, g := range shown {
				if g != nil {
					from(g.Start)
				}
			}
			vias := usage.Vias(since.Add(-time.Minute))
			// one index of the recording store for every title and size
			records := sessions.ReadGatewayRecords()
			out.Sessions = slices.Grow(out.Sessions, len(shown))
			list := view.Sessions
			for _, g := range shown {
				if g != nil {
					gs := sessions.MergeExternal(nil, []sessions.ExternalSession{gatewayListed(*g, records.Title)})[0]
					addCodexModelEffort(&gs, modelEffort)
					// its size is the conversation text magpie recorded of it
					m := sessions.Managed{Session: gs, Deletable: true, Size: records.Size(gs.Agent, gs.ID)}
					out.Sessions = append(out.Sessions, managedJSON{Managed: m, Via: vias.Of(gs.Agent + "|" + gs.ID), Labels: labelsOf(marked, &gs)})
					continue
				}
				s := &list[0]
				list = list[1:]
				addCodexModelEffort(&s.Session, modelEffort)
				s.Path = tilde(s.Path)
				via := viaOf(vias, s.Session)
				// plain claude's or claude-magpie's, by where its last turn went
				sessions.ClaudeSide(&s.Session, usage.LastVia(via))
				out.Sessions = append(out.Sessions, managedJSON{Managed: *s, Via: via, Keys: otherKeys(s.Session), Labels: labelsOf(marked, &s.Session)})
			}
		}
		// 500 rows are ~500 KB, asked for on every visit to the page, and
		// one or two of them change while an agent works
		writeJSONRows(rw, r, "sessions", rowsOf[managedJSON](out.Sessions), out)
	})
	// search is the sessions of ?agent= whose conversation says ?q=, newest
	// first, each with the words round its first match (YOU on Discord). A
	// new query from the page cancels the request, and with it the search.
	// With only=typed, only what the user typed in each turn is searched
	// (choco9527 on Discord). agent=* searches every agent's.
	mux.HandleFunc("GET /api/sessions/search", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		agent, typed := q.Get("agent"), q.Get("only") == "typed"
		if agent != sessions.EveryAgent {
			writeJSON(rw, searchSessions(r.Context(), agent, q.Get("q"), typed, searchBudget))
			return
		}
		found, err := searchEvery(r.Context(), q.Get("q"), typed, searchBudget)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, found)
	})
	// said is the sessions of every agent (or ?agent='s, or every agent
	// but ?not='s) whose conversation says ?q=, from the index of what was
	// said in them (sessions.SearchSaid): the Sessions page's hits in
	// other agents, asked with not= the agent shown, so that its own hits
	// don't fill the limit (cryingLiu on X). only=typed as for search.
	mux.HandleFunc("GET /api/sessions/said", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		search := sessions.SearchSaid
		if q.Get("only") == "typed" {
			search = sessions.SearchSaidTyped
		}
		found, err := search(r.Context(), sessions.NeedleOf(q.Get("q")), q.Get("agent"), q.Get("not"), min(max(limit, 1), 100))
		if err != nil && !errors.Is(err, sessions.ErrNoWords) {
			fail(rw, err)
			return
		}
		writeJSON(rw, saidJSONOf(found))
	})
	// delete moves the sessions named to magpie's trash, one by one; one
	// still being written is left, and said so. One seen only through the
	// gateway, of any agent, has what magpie keeps of it moved there.
	mux.HandleFunc("POST /api/sessions/delete", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string   `json:"agent"`
			IDs   []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, deleteSessions(in.Agent, in.IDs))
	})
	// codex-provider moves Codex sessions to another provider, each to its
	// own (the one Codex uses now, or the one it had, to undo): Codex's
	// history lists only the sessions of the provider it uses (#887).
	mux.HandleFunc("POST /api/sessions/codex-provider", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Moves []struct {
				ID string `json:"id"`
				To string `json:"to"`
			} `json:"moves"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		// stuck: a session that can't move at all (sessions.StuckError),
		// from the provider it stays on
		type refused struct {
			ID     string `json:"id"`
			Error  string `json:"error"`
			Active bool   `json:"active"`
			Stuck  bool   `json:"stuck,omitempty"`
			From   string `json:"from,omitempty"`
		}
		out := struct {
			Moved   []sessions.CodexMove `json:"moved"`
			Refused []refused            `json:"refused"`
		}{Moved: []sessions.CodexMove{}, Refused: []refused{}}
		for _, m := range in.Moves {
			mv, err := sessions.MoveCodexProvider(m.ID, m.To)
			if err != nil {
				r := refused{ID: m.ID, Error: err.Error(), Active: errors.Is(err, sessions.ErrActive)}
				var stuck *sessions.StuckError
				if errors.As(err, &stuck) {
					r.Stuck, r.From = true, stuck.From
				}
				out.Refused = append(out.Refused, r)
				continue
			}
			mv.Backup = tilde(mv.Backup)
			out.Moved = append(out.Moved, mv)
		}
		forgetStats()
		writeJSON(rw, out)
	})
	mux.HandleFunc("POST /api/sessions/restore", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		t, err := sessions.Restore(in.Key)
		if err != nil {
			fail(rw, err)
			return
		}
		forgetStats()
		writeJSON(rw, map[string]string{"agent": t.Agent, "id": t.ID, "title": cmp.Or(t.Title, t.ID)})
	})
	// purge erases trashed sessions for good: the keys named, or every one
	// the trash lists with all. Each key is checked by sessions.Purge, which
	// removes only a session's folder in magpie's trash.
	mux.HandleFunc("POST /api/sessions/purge", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Keys []string `json:"keys"`
			All  bool     `json:"all"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.All {
			in.Keys = nil
			for _, t := range sessions.Trash() {
				in.Keys = append(in.Keys, t.Key)
			}
		}
		type refused struct {
			Key   string `json:"key"`
			Error string `json:"error"`
		}
		out := struct {
			Purged  []string  `json:"purged"`
			Refused []refused `json:"refused"`
		}{Purged: []string{}, Refused: []refused{}}
		for _, k := range in.Keys {
			if err := sessions.Purge(k); err != nil {
				out.Refused = append(out.Refused, refused{Key: k, Error: err.Error()})
				continue
			}
			out.Purged = append(out.Purged, k)
		}
		writeJSON(rw, out)
	})
}

// forgetStats has the Usage page's session stats read again: a session
// deleted or restored changes them.
func forgetStats() {
	statsMemo.Lock()
	statsMemo.m = nil
	statsMemo.Unlock()
}

// searchHitMax is the most sessions a search lists, and searchBudget how
// long it reads before it says what it found so far.
const searchHitMax = 200

var searchBudget = 8 * time.Second

type searchHitJSON struct {
	Agent string `json:"agent"`
	ID    string `json:"id"`
	sessions.Hit
}

type searchJSON struct {
	Hits []searchHitJSON `json:"hits"`
	// Searched is how many sessions were read, of Total that could be
	Searched int `json:"searched"`
	Total    int `json:"total"`
	// Cut: it stopped before reading them all, at searchHitMax hits or
	// out of time
	Cut bool `json:"cut,omitempty"`
	// Unread: the agent's own sessions can't be read here (a database),
	// only those magpie recorded through the gateway are searched
	Unread bool `json:"unread,omitempty"`
	// Indexed of Listed sessions are in the index a search of every agent's
	// asks, fewer while it is first made; Listing: they are still being
	// found
	Indexed int  `json:"indexed,omitempty"`
	Listed  int  `json:"listed,omitempty"`
	Listing bool `json:"listing,omitempty"`
}

// searchJob is a session a search reads.
type searchJob struct {
	s    sessions.Session
	last time.Time
}

// searchSessions reads an agent's sessions and keeps those that say what was
// asked, or whose user typed it when typed; every one is read only to its
// first match.
func searchSessions(ctx context.Context, agentID, query string, typed bool, budget time.Duration) searchJSON {
	out := searchJSON{Hits: []searchHitJSON{}}
	needle := sessions.NeedleOf(query)
	if agentID == "" || utf8.RuneCountInString(needle) < 2 {
		return out
	}
	var jobs []searchJob
	native := map[string]bool{}
	if sessions.HasTranscript(agentID) {
		for _, m := range sessions.ListAgent(agentID) {
			// every id the gateway can know it by (a ZCode session's bare
			// id, #5754), so its record is not searched again below
			for _, k := range sessions.GatewayKeys(m.Session) {
				if a, id, ok := strings.Cut(k, "|"); ok && a == agentID {
					native[id] = true
				}
			}
			jobs = append(jobs, searchJob{m.Session, m.Last})
		}
	} else {
		// what magpie recorded of them through the gateway is still read
		out.Unread = true
		for _, m := range sessions.ListAgent(agentID) {
			native[m.ID] = true
			jobs = append(jobs, searchJob{sessions.Session{Gateway: true, Agent: m.Agent, ID: m.ID}, m.Last})
		}
	}
	for _, g := range listedGateway(usage.GatewayLasts()) {
		if g.Agent == agentID && !native[g.ID] {
			jobs = append(jobs, searchJob{sessions.Session{Gateway: true, Agent: g.Agent, ID: g.ID}, g.Last})
		}
	}
	out.read(ctx, jobs, needle, typed, budget)
	return out
}

// searchEvery is searchSessions over every agent's sessions, for the page's
// list of all of them. Their own are looked up in the index of what was
// said (sessions.SearchSaid), which reads only those that say it; what
// magpie recorded of the ones seen only through its gateway isn't in it,
// and is read as for one agent.
func searchEvery(ctx context.Context, query string, typed bool, budget time.Duration) (searchJSON, error) {
	out := searchJSON{Hits: []searchHitJSON{}}
	needle := sessions.NeedleOf(query)
	if utf8.RuneCountInString(needle) < 2 {
		return out, nil
	}
	search := sessions.SearchSaid
	if typed {
		search = sessions.SearchSaidTyped
	}
	said, err := search(ctx, needle, "", "", searchHitMax)
	if err != nil && !errors.Is(err, sessions.ErrNoWords) {
		return out, err
	}
	listed := listedGateway(usage.GatewayLasts())
	of := map[string]bool{}
	for _, g := range listed {
		of[g.Agent] = true
	}
	native := sessions.NativeIDs(of)
	var jobs []searchJob
	for _, g := range listed {
		if !native[g.Agent][g.ID] {
			jobs = append(jobs, searchJob{sessions.Session{Gateway: true, Agent: g.Agent, ID: g.ID}, g.Last})
		}
	}
	out.read(ctx, jobs, needle, typed, budget)
	for _, h := range said.Hits {
		out.Hits = append(out.Hits, searchHitJSON{Agent: h.Session.Agent, ID: h.Session.ID, Hit: h.Hit})
	}
	out.Searched += said.Searched
	out.Total += said.Total
	out.Cut = out.Cut || said.Cut
	out.Indexed, out.Listed, out.Listing = said.Indexed, said.Total, said.Listing
	return out, nil
}

// read reads the sessions of jobs, newest first, a few at once, for
// needle, until budget is up, and adds what it found to out.
func (out *searchJSON) read(ctx context.Context, jobs []searchJob, needle string, typed bool, budget time.Duration) {
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].last.After(jobs[j].last) })
	out.Total = len(jobs)
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type found struct {
		i   int
		hit sessions.Hit
		ok  bool
	}
	work := make(chan int)
	results := make(chan found)
	var wg sync.WaitGroup
	for range min(4, max(1, runtime.NumCPU()/2)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				var f found
				f.i = i
				s := jobs[i].s
				switch {
				case s.Gateway && typed:
					f.hit, f.ok, _ = sessions.SearchGatewayTyped(ctx, s.Agent, s.ID, needle)
				case s.Gateway:
					f.hit, f.ok, _ = sessions.SearchGateway(ctx, s.Agent, s.ID, needle)
				case typed:
					f.hit, f.ok, _ = sessions.SearchSessionTyped(ctx, s, needle)
				default:
					f.hit, f.ok, _ = sessions.SearchSession(ctx, s, needle)
				}
				select {
				case results <- f:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(work)
		for i := range jobs {
			select {
			case work <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	var hits []found
	for f := range results {
		if ctx.Err() != nil {
			break
		}
		out.Searched++
		if f.ok {
			hits = append(hits, f)
			if len(hits) >= searchHitMax {
				break
			}
		}
	}
	if out.Searched < out.Total {
		out.Cut = true
	}
	cancel()
	for range results {
		// what the readers were on ends with the cancel
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].i < hits[j].i })
	for _, f := range hits {
		s := jobs[f.i].s
		out.Hits = append(out.Hits, searchHitJSON{Agent: s.Agent, ID: s.ID, Hit: f.hit})
	}
}

// saidJSON is what the page shows of a search over every agent
// (sessions.SearchSaid): of each session, what its row says.
type saidJSON struct {
	Hits    []saidHitJSON `json:"hits"`
	Indexed int           `json:"indexed"`
	Total   int           `json:"total"`
	Cut     bool          `json:"cut,omitempty"`
	Listing bool          `json:"listing,omitempty"`
}

type saidHitJSON struct {
	Agent      string       `json:"agent"`
	ID         string       `json:"id"`
	Title      string       `json:"title,omitempty"`
	Cwd        string       `json:"cwd,omitempty"`
	Last       time.Time    `json:"last"`
	WSL        string       `json:"wsl,omitempty"`
	Transcript bool         `json:"transcript"`
	Hit        sessions.Hit `json:"hit"`
}

func saidJSONOf(f sessions.SaidFound) saidJSON {
	out := saidJSON{Hits: make([]saidHitJSON, 0, len(f.Hits)), Indexed: f.Indexed, Total: f.Total, Cut: f.Cut, Listing: f.Listing}
	for _, h := range f.Hits {
		s := h.Session
		out.Hits = append(out.Hits, saidHitJSON{Agent: s.Agent, ID: s.ID, Title: s.Title, Cwd: s.Cwd, Last: s.Last, WSL: s.WSL, Transcript: true, Hit: h.Hit})
	}
	return out
}

// RefusedSession is a session a delete left, and why.
type RefusedSession struct {
	ID     string `json:"id"`
	Error  string `json:"error"`
	Active bool   `json:"active"`
}

// DeletedSessions is what a delete did.
type DeletedSessions struct {
	Deleted []string         `json:"deleted"`
	Refused []RefusedSession `json:"refused"`
}

// deleteSessions moves the agent's sessions named to magpie's trash, one by
// one; one still being written is left, and said so. One seen only through
// the gateway has what magpie keeps of it moved there.
func deleteSessions(agentID string, ids []string) DeletedSessions {
	// the gateway sessions as listed: those with no native session
	native := sessions.NativeIDs(map[string]bool{agentID: true})[agentID]
	listed := map[string]usage.GatewayLast{}
	// every gateway session by its key, whose record a native
	// session's delete hides (sessions.DeleteSeen)
	seen := map[string]bool{}
	for _, g := range listedGateway(usage.GatewayLasts()) {
		seen[g.Agent+"|"+g.ID] = true
		if g.Agent == agentID && !native[g.ID] {
			listed[g.ID] = g
		}
	}
	out := DeletedSessions{Deleted: []string{}, Refused: []RefusedSession{}}
	for _, id := range ids {
		var err error
		if g, ok := listed[id]; ok {
			_, err = sessions.DeleteGateway(g.Agent, g.ID, g.ID, g.Last)
		} else if sessions.Forgettable(agentID) {
			// an uninstalled agent's rows of a database magpie only
			// reads: they leave the list, its files are not touched
			_, err = sessions.Forget(agentID, id)
		} else if !sessions.Deletable(agentID) {
			err = errors.New("magpie can't delete this agent's sessions")
		} else {
			_, err = sessions.DeleteSeen(agentID, id, func(key string) bool { return seen[key] })
		}
		if err != nil {
			out.Refused = append(out.Refused, RefusedSession{ID: id, Error: err.Error(), Active: errors.Is(err, sessions.ErrActive)})
			continue
		}
		out.Deleted = append(out.Deleted, id)
	}
	forgetStats()
	return out
}

// TrashAgentSessions moves every session magpie lists of the agent to its
// trash, as the Sessions page's delete does with each: its own sessions,
// and those seen only through the gateway. An agent's CLI uninstalled from
// magpie takes them along when the user asks (haha1897 on X).
func TrashAgentSessions(agentID string) DeletedSessions {
	var ids []string
	have := map[string]bool{}
	for _, m := range sessions.ListAgent(agentID) {
		if !have[m.ID] {
			have[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	native := sessions.NativeIDs(map[string]bool{agentID: true})[agentID]
	for _, g := range listedGateway(usage.GatewayLasts()) {
		if g.Agent == agentID && !native[g.ID] && !have[g.ID] {
			have[g.ID] = true
			ids = append(ids, g.ID)
		}
	}
	return deleteSessions(agentID, ids)
}
