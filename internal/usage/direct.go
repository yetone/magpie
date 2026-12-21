package usage

import (
	"sort"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// Direct is a period's calls the agents made on their own, which the gateway
// never saw: those their session files record (Codex, Claude Code, Claude
// Desktop…), summed up as Summarize sums the gateway's, by agent, model and
// account. The Usage page's Requests tab and the tray panel count them
// beside the gateway's; magpie usage and the TUI show them in a part of
// their own (Kumo31 on Discord: Codex used outside magpie was on the
// window's Usage tab but not in magpie usage).
func Direct(p Period) Summary {
	now := localNow()
	return direct(p, now, directRows(p, now))
}

// Summaries is Summarize(p) and Direct(p) asked at one moment, for a page
// that shows the two together: asked one after the other, midnight could
// fall between them and set one day's calls through magpie beside the next
// day's calls not through it. The gateway's sessions are its top
// summaryCacheSessions (SummarizeTop), of its SessionCount: a page lists a
// few, and the summary of a long history is then kept rather than worked
// out again.
func Summaries(p Period) (Summary, Summary) {
	now := localNow()
	return topSummary(p, now, summaryCacheSessions), direct(p, now, directRows(p, now))
}

// SummariesWhere is Summaries of the calls f keeps, the gateway's and the
// agents' own alike (#10921): magpie usage --agent, --key, --model.
func SummariesWhere(p Period, f Filter) (Summary, Summary) {
	if f == (Filter{}) {
		return Summaries(p)
	}
	now := localNow()
	rows := directRows(p, now)
	kept := rows[:0]
	for _, r := range rows {
		if f.keepsRecord(&r.Record, r.SessionRole != "", r.Subagent, r.ParentAgent) {
			kept = append(kept, r)
		}
	}
	return whereSummary(p, now, f), direct(p, now, kept)
}

// directRows are the rows of LedgerOfAt(p, Filter{}, now) that Direct sums,
// the calls the agents' session files record that the gateway did not see,
// worked out without the rest: the gateway's own calls are only matched
// against them, from the blocks of the ledger's index as they are, not each
// made into a priced row. Over a long history (Vantiboo1ean, ~750k
// requests) those were most of the TUI's and magpie usage's wait.
// SummarizeAllTopIn is SummarizeTopIn with this computer's own agent session
// calls (not through magpie, as Direct counts them) merged into the same
// totals, timeline, agents, models, accounts and sessions, so the Usage
// Overview can match the Requests tab's scope (ming_li52905 on X).
func SummarizeAllTopIn(p Period, n int, zone *time.Location) Summary {
	if zone == nil {
		zone = Zone("")
	}
	now := Clock().In(zone)
	gw := topSummary(p, now, n)
	return mergeDirect(gw, p, now, directRows(p, now), n)
}

func directRows(p Period, now time.Time) []Row {
	readCleared()
	since, until := p.Since(now), p.Until(now)
	reader := LogCalls
	if reader == nil {
		reader = sessions.Calls
	}
	logs, others := ownCalls(reader(since)), sharedRecords(since)
	matched := map[int]bool{}
	actors := map[int]string{}
	_, _, compactions := duplicateCodexCalls(logs)
	if len(logs) > 0 {
		local := &rowChunk{}
		for i, c := range logs {
			r := logRecord(c)
			r.Agent = c.Agent
			local.add(Row{Record: r, Source: "log", codexActor: codexActor(c)}, c.Msg, int64(i), c.Error != "")
		}
		var gateways []*rowChunk
		for _, b := range readLogSnapshot().blocks {
			if !since.IsZero() && b.Latest.Before(since.Add(-24*time.Hour)) {
				continue
			}
			if c := b.unpack(); c != nil {
				gateways = append(gateways, c)
			}
		}
		duplicates := foldCodexRows([]*rowChunk{local})
		pairs, _ := codexChunkResponsePairs(gateways, []*rowChunk{local}, duplicates)
		for ref := range matchedBlocks(gateways, []*rowChunk{local}, duplicates, withMessagePairs(gateways, []*rowChunk{local}, duplicates, pairs), since, false).all() {
			matched[ref.Index] = true
		}
		for ref := range duplicates.all() {
			matched[ref.Index] = true
		}
		for i, call := range logs {
			if i < local.codexActors.len() && local.codexActors.at(i) != call.ThreadID {
				actors[i] = local.codexActors.at(i)
			}
		}
	}
	rows, _, _, _ := ledgerMatched(since, until, Filter{}, nil, logs, others, matched, nil, actors, compactions)
	return rows
}

func direct(p Period, now time.Time, rows []Row) Summary {
	s := Summary{Period: p, Since: p.Since(now), Bucket: "day", Agents: []Group{}, Models: []Group{}, ProviderKeys: []Group{}, Accounts: []Group{}, CallerKeys: []Group{}, Sessions: []Group{}, Series: []Point{}}
	s.Period = p.shown()
	until := p.Until(now)
	agents, models, accounts, sessions := map[string]*Group{}, map[string]*Group{}, map[string]*Group{}, map[string]*Group{}
	put := func(m map[string]*Group, k string, g Group, r Row) {
		if m[k] == nil {
			m[k] = &g
		}
		m[k].addRow(r)
	}
	alias := provider.UsageAlias() // each row priced by its own id already
	for _, r := range rows {
		if r.Source != "log" || r.IsRejected() || r.Time.Before(s.Since) || after(until, r.Time) {
			continue
		}
		s.Totals.addRow(r)
		id := ReportedAs(r.Agent)
		put(agents, id, Group{ID: id}, r)
		if a := agents[id]; r.Time.After(a.Last) {
			a.Last = r.Time
		}
		key, model := pickedKey(r.Provider, r.Model, r.Served, alias)
		put(models, key, Group{ID: key, Provider: r.Provider, Model: model}, r)
		if who := r.Account(); who != "" {
			put(accounts, r.Provider+"@"+who, Group{ID: r.Provider + "@" + who, Provider: r.Provider, Account: who}, r)
		}
		if r.Session != "" {
			put(sessions, id+"|"+r.Session, Group{ID: r.Session, Agent: id}, r)
		}
	}
	list := func(m map[string]*Group) []Group {
		gs := []Group{}
		for _, g := range m {
			gs = append(gs, *g)
		}
		sort.SliceStable(gs, func(i, j int) bool {
			if a, b := gs[i].Tokens(), gs[j].Tokens(); a != b {
				return a > b
			}
			if gs[i].Calls != gs[j].Calls {
				return gs[i].Calls > gs[j].Calls
			}
			return gs[i].ID < gs[j].ID
		})
		return gs
	}
	s.Agents, s.Models, s.Accounts, s.Sessions = list(agents), list(models), list(accounts), list(sessions)
	s.SessionCount = len(s.Sessions)
	return s
}

func mergeDirect(gw Summary, p Period, now time.Time, rows []Row, n int) Summary {
	from, until := p.Since(now), p.Until(now)
	// the rows are read where they lie: a copy of those in the period was
	// as large as the whole history on All, at every poll
	merged := func(r *Row) bool {
		return r.Source == "log" && !r.IsRejected() && !r.Time.Before(from) && !after(until, r.Time)
	}
	var firstDirect time.Time
	some := false
	for i := range rows {
		if r := &rows[i]; merged(r) {
			some = true
			if firstDirect.IsZero() || r.Time.Before(firstDirect) {
				firstDirect = r.Time
			}
		}
	}
	if !some {
		return gw
	}

	s := cloneSummary(gw)
	if p.shown() == All && !firstDirect.IsZero() && (s.Calls == 0 || firstDirect.In(now.Location()).Before(s.Since)) {
		since, bucket, pts := timeline(All, now, firstDirect)
		for _, pt := range s.Series {
			if pt.Calls == 0 {
				continue
			}
			if i := bucketIndex(bucket, since, pt.Time.In(now.Location())); i >= 0 && i < len(pts) {
				pts[i].Totals.Plus(pt.Totals)
			}
		}
		s.Since, s.Bucket, s.Series = since, bucket, pts
	}

	agents := make(map[string]*Group, len(s.Agents))
	for _, g := range s.Agents {
		cp := g
		agents[cp.ID] = &cp
	}
	models := make(map[string]*Group, len(s.Models))
	for _, g := range s.Models {
		cp := g
		models[cp.ID] = &cp
	}
	accounts := make(map[string]*Group, len(s.Accounts))
	for _, g := range s.Accounts {
		cp := g
		accounts[cp.ID] = &cp
	}
	sessions := make(map[string]*Group, len(s.Sessions))
	for _, g := range s.Sessions {
		cp := g
		sessions[cp.Agent+"|"+cp.ID] = &cp
	}
	// a Group is made only for a key not seen yet: taking g's address made
	// one on the heap for every row and every list
	put := func(m map[string]*Group, k string, g Group, r Row) bool {
		p := m[k]
		added := p == nil
		if added {
			p = new(Group)
			*p = g
			m[k] = p
		}
		p.addRow(r)
		return added
	}

	alias := provider.UsageAlias()
	extraSessions := 0
	// the account and session keys are built in kb and looked up as they are
	// (m[string(kb)] makes no string); one is kept only for a new key
	var kb []byte
	putKey := func(m map[string]*Group, a string, sep byte, b string, r *Row, g Group) bool {
		kb = append(append(append(kb[:0], a...), sep), b...)
		p := m[string(kb)]
		added := p == nil
		if added {
			k := string(kb)
			if g.ID == "" {
				g.ID = k
			}
			p = new(Group)
			*p = g
			m[k] = p
		}
		p.addRow(*r)
		return added
	}
	for k := range rows {
		if !merged(&rows[k]) {
			continue
		}
		r := rows[k]
		s.Totals.addRow(r)
		t := r.Time.In(now.Location())
		if i := bucketIndex(s.Bucket, s.Since, t); i >= 0 && i < len(s.Series) {
			s.Series[i].Totals.addRow(r)
		}
		id := ReportedAs(r.Agent)
		put(agents, id, Group{ID: id}, r)
		if a := agents[id]; r.Time.After(a.Last) {
			a.Last = r.Time
		}
		key, model := pickedKey(r.Provider, r.Model, r.Served, alias)
		put(models, key, Group{ID: key, Provider: r.Provider, Model: model}, r)
		if who := r.Account(); who != "" {
			putKey(accounts, r.Provider, '@', who, &r, Group{Provider: r.Provider, Account: who})
		}
		if r.Session != "" {
			if putKey(sessions, id, '|', r.Session, &r, Group{ID: r.Session, Agent: id}) {
				extraSessions++
			}
		}
	}

	list := func(m map[string]*Group) []Group {
		gs := make([]Group, 0, len(m))
		for _, g := range m {
			gs = append(gs, *g)
		}
		sort.SliceStable(gs, func(i, j int) bool {
			if a, b := gs[i].Tokens(), gs[j].Tokens(); a != b {
				return a > b
			}
			if gs[i].Calls != gs[j].Calls {
				return gs[i].Calls > gs[j].Calls
			}
			return gs[i].ID < gs[j].ID
		})
		return gs
	}
	s.Agents, s.Models, s.Accounts, s.Sessions = list(agents), list(models), list(accounts), list(sessions)
	s.SessionCount += extraSessions
	return topOf(s, n)
}
