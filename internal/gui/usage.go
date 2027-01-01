package gui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/clientapp"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The Usage page's JSON is built in usageapi, which the gateway's
// /v1/magpie/usage answers from too.
type (
	usageGroup = usageapi.Group
	usageJSON  = usageapi.Usage
	ledgerRow  = usageapi.Row
	ledgerJSON = usageapi.Ledger
)

var (
	usageState    = usageapi.PageIn
	usageStateAll = usageapi.PageAllIn
	ledgerPage    = usageapi.LedgerPage
	periodOf      = usageapi.PeriodOf
	ledgerFilter  = usageapi.FilterIn
)

func init() {
	usageapi.Clients = func() []usageapi.Client {
		var out []usageapi.Client
		for _, a := range slices.Concat(agent.Looks(), namedClients()) {
			out = append(out, usageapi.Client{ID: a.ID, Name: a.Name, Icon: a.Icon})
		}
		return out
	}
}

// namedClients are the clients the user named from a request's details
// (settings.ClientLooks), those that go by the name of the gateway key
// they send (access.Looks), and the apps found holding a caller's
// connection (clientapp.Found), as agent looks: a client magpie knows as
// an agent is left out, so its own name stands. What the user gave the
// client wins, name and icon each, then the key's own, then the found
// app's. One with no icon at all is drawn by the generic one.
func namedClients() []agent.Look {
	m := settings.ClientLooksNow()
	found := clientapp.Found()
	keys := access.Looks()
	if len(m) == 0 && len(found) == 0 && len(keys) == 0 {
		return nil
	}
	looks := make(map[string]settings.ClientLook, len(m)+len(found)+len(keys))
	for id, f := range found {
		looks[id] = settings.ClientLook{Name: f.Name, Icon: f.Icon}
	}
	// a key's own name and picture stand over an app found under the same
	// name; of two keys one name stands for, the first with a picture
	byKey := map[string]settings.ClientLook{}
	for _, k := range keys {
		id := gateway.KeyClient(k.Name)
		if had, ok := byKey[id]; id != "" && (!ok || had.Icon == "" && k.Icon != "") {
			byKey[id] = settings.ClientLook{Name: k.Name, Icon: k.Icon}
		}
	}
	for id, l := range byKey {
		looks[id] = settings.ClientLook{Name: l.Name, Icon: cmp.Or(l.Icon, looks[id].Icon)}
	}
	for id, l := range m {
		f := looks[id]
		if l.Name == "" {
			l.Name = f.Name
		}
		if l.Icon == "" {
			l.Icon = f.Icon
		}
		looks[id] = l
	}
	out := make([]agent.Look, 0, len(looks))
	for id, l := range looks {
		if usage.IsAgent(id) || usage.IsAgent(strings.ToLower(id)) || l.Name == "" {
			continue
		}
		if l.Icon == "" {
			l.Icon = "generic"
		}
		out = append(out, agent.Look{ID: id, Name: l.Name, Shared: l.Name, Icon: l.Icon})
	}
	slices.SortFunc(out, func(a, b agent.Look) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// csvStamp names the selected day, or, when no day is selected, the period
// and the day of now, the moment its rows were read at.
func csvStamp(p usage.Period, day string, now time.Time) string {
	if _, err := time.Parse(time.DateOnly, day); err == nil {
		return "magpie-requests-day-" + day
	}
	if p.IsRange() { // the days picked, which already say when
		// a minute an end names ("T09:30") without the colon Windows
		// doesn't take in a file name
		return "magpie-requests-" + strings.ReplaceAll(strings.Replace(string(p), "..", "-to-", 1), ":", "")
	}
	// a rolling window ("last:24h0m0s") without the colon, which Windows
	// doesn't take in a file name (#2075)
	return "magpie-requests-" + strings.ReplaceAll(string(p), ":", "-") + "-" + now.Format(time.DateOnly)
}

// contentJSON is what was said in a request, or why it can't be told.
type contentJSON struct {
	Found bool `json:"found"`
	// Why not: "session" (the request named none, and none of agy's steps
	// is its alone), "agent" (its agent's files don't say what was said in
	// one call: Readers names the agents whose do, and Sessions says its
	// whole conversations are on the Sessions page), "off" (reading its
	// agent's session files is turned off), "missing" (the files have no
	// such call: deleted, moved, or not written yet) or "read" (the file
	// wouldn't read)
	Why      string   `json:"why,omitempty"`
	Readers  []string `json:"readers,omitempty"`
	Sessions bool     `json:"sessions,omitempty"`
	// Session: the conversation an agy request the gateway logged, which
	// names none, was found in
	Session string `json:"session,omitempty"`
	Model   string `json:"model,omitempty"`
	sessions.Content
}

// contentReaders are the names of the agents whose session files say
// what was said in each request (sessions.ContentAgents), as the pages
// name them.
func contentReaders() []string {
	names := map[string]string{}
	for _, a := range agent.Looks() {
		names[a.ID] = a.Name
	}
	var out []string
	for _, id := range sessions.ContentAgents() {
		out = append(out, cmp.Or(names[id], id))
	}
	return out
}

// requestContent finds the call a request is in its agent's session files and reads it.
// tokens are a gateway request's counts: agy sends no session header, so
// its request is found by them (sessions.FindAgyStep), as usage pairs it.
func requestContent(agent, session string, from, to, at time.Time, tokens sessions.Tokens) contentJSON {
	out := contentJSON{Content: sessions.Content{Input: []sessions.Part{}, Output: []sessions.Part{}}}
	// an agy request the gateway logged; the Antigravity app's gateway
	// serves an agy with no row of its own (usage's agyGateway)
	agyStep := session == "" && (agent == "agy" || agent == "antigravity")
	switch {
	case session == "" && !agyStep:
		out.Why = "session"
	case !agyStep && !sessions.HasContent(agent):
		out.Why, out.Readers, out.Sessions = "agent", contentReaders(), sessions.HasTranscript(agent)
	case !agyStep && !sessions.Reads(agent):
		out.Why = "off"
	default:
		var c sessions.Call
		var ok bool
		if agyStep {
			if c, ok = sessions.FindAgyStep(at, tokens); !ok {
				out.Why = "session"
				break
			}
		} else if c, ok = sessions.FindCall(session, from, to, at); !ok {
			out.Why = "missing"
			break
		}
		// Cindy's calls are its Codex rollouts', agy transcripts' and Pi's
		// files', and only the first two say what was said by the call
		if !sessions.CallHasContent(c) {
			out.Why, out.Readers, out.Sessions = "agent", contentReaders(), sessions.HasTranscript(agent)
			break
		}
		content, err := sessions.ContentOf(c)
		if err != nil {
			out.Why = "read"
			break
		}
		out.Found, out.Model, out.Content = true, c.Model, content
		if agyStep {
			out.Session = c.Session
		}
	}
	return out
}

// usageUnread answers a page of usage that wasn't worked out, and says
// whether it was one: a reader gone is answered nothing, and one past
// those waiting their turn (usage.ErrQueryBusy) is told to ask again.
func usageUnread(rw http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, usage.ErrQueryBusy) {
		rw.Header().Set("Retry-After", "1")
		http.Error(rw, err.Error(), http.StatusServiceUnavailable)
	}
	return true
}

func usageRoutes(mux *http.ServeMux, w Windows) {
	mux.HandleFunc("GET /api/usage", coldTurn(func(rw http.ResponseWriter, r *http.Request) {
		// the days and hours of the reader's zone, which the page names
		q := r.URL.Query()
		page := usageState
		if q.Get("via") == "all" {
			page = usageStateAll
		}
		out := page(periodOf(q.Get("period")), usageapi.ZoneOf(r))
		if q.Get("sessions") == "0" {
			// Only this reply: leave the cached summary and its count alone.
			out.Sessions = nil
		}
		writeJSON(rw, out)
	}))
	// the providers a deleted one's calls can be merged into: those there
	// are now and shown, by name
	mux.HandleFunc("GET /api/usage/deleted/into", func(rw http.ResponseWriter, r *http.Request) {
		type target struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Icon string `json:"icon"`
		}
		out := []target{}
		for _, p := range provider.All() {
			if p.Hidden {
				continue
			}
			name, icon := p.Shown(), p.Icon
			if name == "" {
				n, i := provider.KnownFace(p.ID)
				name = n
				if icon == "" {
					icon = i
				}
			}
			if name == "" {
				name = p.ID
			}
			out = append(out, target{p.ID, name, icon})
		}
		writeJSON(rw, out)
	})
	// a clear of usage from the Usage page (CrazyMouse_TT on X): the calls up to
	// now of one provider's model, or of everything with both "", stop
	// being counted on the usage pages. usage.jsonl keeps them, and a key's
	// spending limit and the allowances still count them
	// (settings.UsageCleared).
	mux.HandleFunc("POST /api/usage/clear", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Provider, Model string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if err := settings.ClearUsage(in.Provider, in.Model, usage.Clock()); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"ok": true})
	})
	// a deleted provider's calls, as the Usage page lists them under id:
	// merged into a provider there is now (Into, "" to part them again)
	// or shown by a name of the user's (Name, "" for its own); one not
	// sent stays as it is (CyberCaius on Discord)
	mux.HandleFunc("POST /api/usage/deleted", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			ID   string
			Into *string
			Name *string
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Into != nil {
			if err := provider.MergeDeleted(in.ID, *in.Into); err != nil {
				fail(rw, err)
				return
			}
		}
		if in.Name != nil {
			if err := provider.NameDeleted(in.ID, *in.Name); err != nil {
				fail(rw, err)
				return
			}
		}
		writeJSON(rw, map[string]bool{"ok": true})
	})
	// the ledger: the period's calls, newest first, a page at a time
	mux.HandleFunc("GET /api/usage/requests", coldTurn(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		remotes := usageapi.ReadRemotes()
		l, err := usageapi.LedgerPageOf(r.Context(), periodOf(q.Get("period")), ledgerFilter(r), offset, limit, labelPick(q.Get("label")))
		if usageUnread(rw, err) {
			return
		}
		labelRequests(&l)
		titleRequests(&l)
		if q.Get("chart") == "0" {
			// another page of what the reader shows already: its chart and
			// rankings, most of the reply, are the same and it keeps them
			l.Series, l.By = nil, nil
		}
		writeJSON(rw, usageapi.LedgerHere{Ledger: l, Remotes: remotes})
	}))
	// the MCP tool calls magpie saw over a period (24h, 7d, 30d), by server
	// and tool: the Library's MCP page counts each server's from it, and
	// its activity view draws it
	mux.HandleFunc("GET /api/usage/mcp", coldTurn(func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, usage.MCPActivityOf(r.URL.Query().Get("period"), time.Now()))
	}))
	// the gateway's bytes up and down so far and its requests in flight,
	// which the Requests read a moment apart for how fast its traffic flows
	// now; {} when another magpie serves the gateway
	mux.HandleFunc("GET /api/usage/traffic", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, trafficNow())
	})
	// the heatmap (#1369): the last 53 weeks a day each, of the requests the
	// page's filters keep, read from the same index as the page, coalesced
	// and kept briefly while the log is actively written (#10229)
	mux.HandleFunc("GET /api/usage/heatmap", coldTurn(func(rw http.ResponseWriter, r *http.Request) {
		h, err := usageapi.HeatmapIn(r.Context(), ledgerFilter(r), labelPick(r.URL.Query().Get("label")))
		if usageUnread(rw, err) {
			return
		}
		writeJSON(rw, h)
	}))
	// the year in review (0x0717_ on X): ?year= (this one when none), of
	// every call the page counts, read on this computer and sent nowhere
	if !isWeb(w) {
		mux.HandleFunc("POST /api/usage/recap/video", saveUsageVideo)
	}
	mux.HandleFunc("GET /api/usage/recap", coldTurn(func(rw http.ResponseWriter, r *http.Request) {
		year, _ := strconv.Atoi(r.URL.Query().Get("year"))
		if r.URL.Query().Get("story") == "1" {
			serveUsageStory(rw, r, year)
			return
		}
		rc, err := usageapi.RecapOf(r.Context(), year, usageapi.ZoneOf(r))
		if usageUnread(rw, err) {
			return
		}
		writeJSON(rw, rc)
	}))
	// what was said in one request, read from the agent's session file when the
	// row is opened, between two times (the call's own, or a gateway request's
	// span): magpie keeps no copy
	mux.HandleFunc("GET /api/usage/requests/content", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, err1 := time.Parse(time.RFC3339Nano, q.Get("from"))
		to, err2 := time.Parse(time.RFC3339Nano, q.Get("to"))
		if err1 != nil || err2 != nil {
			http.Error(rw, "from and to are times", http.StatusBadRequest)
			return
		}
		// at: when the call should have ended (a gateway request's start and
		// its time); none is the window's end
		at, err := time.Parse(time.RFC3339Nano, q.Get("at"))
		if err != nil {
			at = to
		}
		// a gateway request's counts, for one that names no session
		n := func(k string) int { v, _ := strconv.Atoi(q.Get(k)); return v }
		tokens := sessions.Tokens{Input: n("in"), Output: n("out"), CacheRead: n("cache_read"), CacheWrite: n("cache_write")}
		writeJSON(rw, requestContent(q.Get("agent"), q.Get("session"), from, to, at, tokens))
	})
	// the same CSV to a browser (magpie web), which saves it itself
	mux.HandleFunc("GET /api/usage/requests.csv", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p := periodOf(q.Get("period"))
		// one moment for the rows and the day in the file's name, the
		// reader's day
		f := ledgerFilter(r)
		now := usage.Clock().In(f.Zone)
		rows := usage.NameLevels(usage.RowsOfSessions(usage.LedgerOfAt(p, f, now).Rows, labelPick(q.Get("label"))))
		if err := usage.NotCounted(len(rows)); err != nil {
			fail(rw, err) // an empty file says there were none
			return
		}
		rw.Header().Set("Content-Type", "text/csv; charset=utf-8")
		rw.Header().Set("Content-Disposition", `attachment; filename="`+csvStamp(p, q.Get("day"), now)+`.csv"`)
		usage.WriteSheet(rw, rows)
	})
	// the rows the ledger shows, all its pages, as a CSV in Downloads
	mux.HandleFunc("POST /api/usage/requests/export", func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		p := periodOf(q.Get("period"))
		f := ledgerFilter(r)
		now := usage.Clock().In(f.Zone)
		rows := usage.NameLevels(usage.RowsOfSessions(usage.LedgerOfAt(p, f, now).Rows, labelPick(q.Get("label"))))
		if err := usage.NotCounted(len(rows)); err != nil {
			fail(rw, err)
			return
		}
		var b bytes.Buffer
		if err := usage.WriteSheet(&b, rows); err != nil {
			fail(rw, err)
			return
		}
		dir := downloads()
		stamp := csvStamp(p, q.Get("day"), now)
		name := filepath.Join(dir, stamp+".csv")
		for i := 2; ; i++ { // never over an earlier one
			if _, err := os.Stat(name); err != nil {
				break
			}
			name = filepath.Join(dir, fmt.Sprintf("%s-%d.csv", stamp, i))
		}
		if err := edit.WriteAtomic(name, b.Bytes()); err != nil {
			fail(rw, err)
			return
		}
		_ = w.OpenFolder(dir) // saved either way; the path is in the answer
		writeJSON(rw, map[string]any{"path": tilde(name), "rows": len(rows)})
	})
	// The subscriptions' quotas, the plans' bought with a key, and the
	// keys' balances come from the
	// vendors, which can be slow or unreachable, so the page asks for them
	// apart from the local log.
	// ?asked=1 is the user opening or refreshing the page: Claude Code's
	// own /usage is run at once (provider.AskClaudeUsage).
	// Only then are they read while the user has allowances read only
	// when asked (#1518).
	// &all=1 is the user's Refresh of every allowance by hand (the tray
	// panel's, the Usage page's, routing's): each saved Claude account's
	// /usage is run too, as its card's refresh runs it (#5380); opening
	// the page asks without it.
	// &open=1 is the tray panel's Allowances opened: with the background
	// refresh on (provider.QuotaEvery), what it read last comes back at
	// once, and no vendor is asked (Axel Burks on Discord).
	// ?kept=1 is the Usage page with its Refresh every at Off: what was
	// read last, and nothing is read for it (provider.LeftUnread).
	mux.HandleFunc("GET /api/usage/quotas", func(rw http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		kept := r.URL.Query().Get("kept") != ""
		if q := r.URL.Query(); kept {
			ctx = provider.LeftUnread(ctx)
		} else if q.Get("open") != "" && provider.QuotaEvery() > 0 {
			ctx = provider.KeptOnly(ctx)
		} else if q.Get("asked") != "" {
			if q.Get("all") != "" {
				provider.AskEveryClaudeUsage()
			} else {
				provider.AskClaudeUsage()
			}
			ctx = provider.Asked(ctx)
		}
		// its cards are looked at now, and it asks again while a read is
		// under way (X-Magpie-Reading)
		if !kept {
			provider.UsageSeen()
		}
		ctx, cancel := context.WithTimeout(provider.InParts(ctx), 12*time.Second)
		defer cancel()
		// a WorkBuddy (China) account's card says how its daily check-in
		// went (#694)
		qs := provider.InProviderOrder(provider.WithCheckins(provider.Quotas(ctx)))
		// and what each window holds whole, by what magpie routed in it
		qs = usage.WithWindowHolds(qs, usage.Clock())
		// and when each began, for its Pace number (fflake33)
		qs = provider.WithWindowStarts(qs, usage.Clock())
		// and how long each runs, for the table's columns (LotusDecoder on X)
		qs = provider.WithWindowPeriods(qs)
		// and which an account can't spend for another window used up,
		// for the accounts' sum (#4791)
		qs = provider.WithHeldWindows(qs, usage.Clock())
		// and which count only models the account was set not to serve,
		// for the Overview and the tray panel to leave out (Axel Burks on
		// Discord)
		qs = provider.WithModelsOff(qs)
		// and which are of an account turned off or paused, for the tray
		// panel and the accounts' strip to leave out (蛋仔 on Discord)
		qs = provider.WithAccountsOff(qs)
		// and which models each of the rest counts, when not every one,
		// for a Routing seat to show only its model's (chen on Discord)
		qs = provider.WithModelScope(qs)
		// and which windows a usage cap counts, for key-plan rows on the
		// Providers page (#10768) and credit-cap notices
		qs = provider.WithCappedList(qs)
		// and which of the rest the menu bar can show, by kind, for
		// Settings to pick among (settings.TrayWindows)
		qs = withTrayKinds(qs)
		// an account's card may be the stale copy a read under way will
		// replace: the page asks again until it has landed (#959)
		if provider.SubscriptionUsageReading() {
			rw.Header().Set("X-Magpie-Reading", "1")
		}
		writeJSON(rw, qs)
	})
	// The Skydive allowance of the ChatGPT accounts drawn now (?user=, one
	// each), apart from the cards above (#11412): [] with Skydive off, and
	// to a page opened from another computer. The page asks after Codex's
	// is in, so this waits 3s at most and has it ask again
	// (X-Magpie-Reading) for the rest. ?kept=1 reads only after a Codex
	// read that the user asked for.
	mux.HandleFunc("GET /api/usage/skydive", func(rw http.ResponseWriter, r *http.Request) {
		out := []provider.SkydiveUsage{}
		if !isWeb(w) || gateway.FromThisComputer(r) {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if r.URL.Query().Get("kept") != "" {
				ctx = provider.LeftUnread(ctx)
			}
			left, reading := provider.SkydiveLeft(ctx, r.URL.Query()["user"])
			if reading {
				rw.Header().Set("X-Magpie-Reading", "1")
			}
			out = append(out, left...)
		}
		writeJSON(rw, out)
	})
	// The spend caps set on API keys and the providers' budgets, what
	// magpie counted spent of each and when it renews, for the tray
	// panel's Allowances tab and Settings' menu bar picks (Goodwu on
	// Discord); only the ones set, and no vendor is asked.
	mux.HandleFunc("GET /api/usage/spendcaps", func(rw http.ResponseWriter, r *http.Request) {
		caps := spendCaps(time.Now(), nil)
		if caps == nil {
			caps = []spendCap{}
		}
		writeJSON(rw, caps)
	})
	// One card read again, from its refresh button (#840): ?provider= and,
	// of a card with several accounts, &user=; the others are left as they
	// were read. The answer is every card, as GET's.
	mux.HandleFunc("POST /api/usage/quotas/refresh", func(rw http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("provider")
		if id == "" {
			http.Error(rw, "provider is required", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		provider.RefreshUsage(ctx, id, r.URL.Query().Get("user"))
		writeJSON(rw, withTrayKinds(provider.WithCappedList(provider.WithModelScope(provider.WithAccountsOff(provider.WithModelsOff(provider.WithHeldWindows(provider.WithWindowPeriods(provider.WithWindowStarts(usage.WithWindowHolds(provider.InProviderOrder(provider.WithCheckins(provider.Quotas(ctx))), usage.Clock()), usage.Clock())), usage.Clock())))))))
	})
	// WorkBuddy's daily check-in pressed now, from the Usage card, for
	// each account not in yet today, as `magpie accounts checkin` does; the
	// card is read again after
	mux.HandleFunc("POST /api/usage/workbuddy-checkin", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInWorkBuddy(ctx)
		if rs == nil {
			rs = []provider.WorkBuddyCheckin{}
		}
		writeJSON(rw, rs)
	})
	// and Trae CN's, for each Trae CN account (#694)
	mux.HandleFunc("POST /api/usage/trae-checkin", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInTrae(ctx)
		if rs == nil {
			rs = []provider.WorkBuddyCheckin{}
		}
		writeJSON(rw, rs)
	})
	// and MiniMax Code's, for each MiniMax Code (China) account (#811)
	mux.HandleFunc("POST /api/usage/minimax-checkin", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInMiniMax(ctx)
		if rs == nil {
			rs = []provider.WorkBuddyCheckin{}
		}
		writeJSON(rw, rs)
	})
	// and Qoder's daily credits, for each Qoder and Qoder CN account
	mux.HandleFunc("POST /api/usage/qoder-checkin", func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInQoder(ctx)
		if rs == nil {
			rs = []provider.WorkBuddyCheckin{}
		}
		writeJSON(rw, rs)
	})
	// and a plugin's own, for each account of the provider it names
	mux.HandleFunc("POST /api/usage/plugin-checkin", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Provider string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Provider == "" {
			fail(rw, errors.New("no provider"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInPlugins(ctx, in.Provider)
		if rs == nil {
			rs = []provider.WorkBuddyCheckin{}
		}
		writeJSON(rw, rs)
	})
	// and a relay's own, for each account of the provider it names
	mux.HandleFunc("POST /api/usage/relay-checkin", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Provider string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Provider == "" {
			fail(rw, errors.New("no provider"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInRelays(ctx, in.Provider)
		if rs == nil {
			rs = []provider.WorkBuddyCheckin{}
		}
		writeJSON(rw, rs)
	})
	// a button a plugin's card names, pressed (auth.action): the plugin
	// runs it for that card's account, and the card is read again
	mux.HandleFunc("POST /api/usage/plugin-action", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Provider, User, ID string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Provider == "" || in.ID == "" {
			fail(rw, errors.New("no provider or action"))
			return
		}
		out, err := runPluginAction(r.Context(), in.Provider, in.User, in.ID)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, out)
	})
	// and one account's, from Settings' Check in now (xiaowu_95660), by
	// its vendor and key as /api/settings lists them: asked once now,
	// whatever its switch says, which it leaves as it is
	mux.HandleFunc("POST /api/usage/checkin-account", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ By, Key string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Key == "" {
			fail(rw, errors.New("no account"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		rs := provider.CheckInAccount(ctx, in.By, in.Key)
		if len(rs) == 0 {
			fail(rw, errors.New("No daily check-in reaches this account"))
			return
		}
		writeJSON(rw, rs[0])
	})
	// the accounts a check-in reaches whose provider is switched off, for
	// the Usage page's folded Switched off group (wxkwxk666 on X): asks
	// nothing, switches nothing on
	mux.HandleFunc("GET /api/usage/checkins/off", func(rw http.ResponseWriter, r *http.Request) {
		qs := provider.OffCheckins()
		if qs == nil {
			qs = []provider.SubscriptionQuota{}
		}
		writeJSON(rw, qs)
	})
	// what was left of each window over time, for the quota cards' curves
	// (#651); ?days= back
	mux.HandleFunc("GET /api/usage/quotas/history", func(rw http.ResponseWriter, r *http.Request) {
		days := r.URL.Query().Get("days")
		since := provider.QuotaHistorySince(days, time.Now())
		// with why a stretch has no readings, where this computer knows
		hs := provider.WithQuotaMisses(provider.QuotaHistories(since, "", ""), since)
		// and a remote magpie's, for its cards (office/codex)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		// asked for on every visit to the Usage page, ~1 MB over 45 days of
		// a few accounts: only those read since are sent again
		writeJSONRows(rw, r, "accounts", rowsOf(append(hs, provider.RemoteQuotaHistories(ctx, days)...), (*rowSum).quotas), struct{}{})
	})
	// Historical whole-window estimates come only from this computer's
	// readings and ledger. Selecting a cycle never asks a vendor.
	mux.HandleFunc("GET /api/usage/quotas/history/holds", func(rw http.ResponseWriter, r *http.Request) {
		args := r.URL.Query()
		from, e1 := time.Parse(time.RFC3339Nano, args.Get("from"))
		to, e2 := time.Parse(time.RFC3339Nano, args.Get("to"))
		now := usage.Clock()
		if e1 != nil || e2 != nil || !from.Before(to) || to.After(now) || args.Get("provider") == "" || args.Get("user") == "" {
			http.Error(rw, "provider, user and a completed time range are required", http.StatusBadRequest)
			return
		}
		hist := provider.QuotaHistories(now.Add(-45*24*time.Hour), args.Get("provider"), args.Get("user"))
		writeJSON(rw, usage.HistoricalWindowHolds(provider.CachedCards(now), hist, from, to))
	})
	// spends one of a Codex account's rate-limit resets, which the page
	// has asked the user about first: the one they chose (Credit, an id
	// of its resets.each), else the one that runs out first; what it did
	// comes back. A card from a remote magpie (Provider "office/codex")
	// has that magpie spend it, on its account (#3850)
	mux.HandleFunc("POST /api/usage/codex-reset", func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ Provider, User, Credit string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Provider != "" && in.Provider != "codex" {
			ctx, cancel := context.WithTimeout(r.Context(), provider.RemoteResetWait+10*time.Second)
			defer cancel()
			out, err := provider.UseRemoteCodexReset(ctx, in.Provider, in.User, in.Credit)
			if err != nil {
				fail(rw, err)
				return
			}
			writeJSON(rw, out)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		out, err := provider.SpendCodexReset(ctx, in.User, in.Credit)
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, out)
	})
}

// trafficJSON is the gateway's bytes so far (gateway.Traffic) with its
// requests in flight and when the bytes were read (sampled_ms); all left
// out when this process serves no gateway.
type trafficJSON struct {
	*gateway.Traffic
	Requests  *int  `json:"requests,omitempty"`
	SampledMS int64 `json:"sampled_ms,omitempty"`
}

// trafficEpoch anchors sampled_ms: Unix milliseconds that move on the
// monotonic clock, so a wall clock set back or forward between two
// readings doesn't skew the rate the page works out from them (#8785).
var trafficEpoch = time.Now()

// trafficNow is what /api/usage/traffic answers.
func trafficNow() trafficJSON {
	gw := served.Load()
	if gw == nil {
		return trafficJSON{}
	}
	t := gw.Traffic()
	at := trafficEpoch.UnixMilli() + time.Since(trafficEpoch).Milliseconds()
	n := gw.Busy().Requests
	return trafficJSON{Traffic: &t, Requests: &n, SampledMS: at}
}

// runPluginAction is a plugin card's action pressed (a test's stand-in
// says what was asked)
var runPluginAction = provider.RunPluginAction
