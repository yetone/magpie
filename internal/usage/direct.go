package usage

import (
	"slices"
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
	return directEach(p, now, func(yield func([]Row)) { directRowsEach(p, now, yield) })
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
	return topSummary(p, now, summaryCacheSessions), directEach(p, now, func(yield func([]Row)) { directRowsEach(p, now, yield) })
}

// SummariesWhere is Summaries of the calls f keeps, the gateway's and the
// agents' own alike (#10921): magpie usage --agent, --key, --model.
func SummariesWhere(p Period, f Filter) (Summary, Summary) {
	if f == (Filter{}) {
		return Summaries(p)
	}
	now := localNow()
	return whereSummary(p, now, f), directEach(p, now, func(yield func([]Row)) {
		directRowsEach(p, now, func(rows []Row) {
			kept := rows[:0]
			for _, r := range rows {
				if f.keepsRecord(&r.Record, r.SessionRole != "", r.Subagent, r.ParentAgent) {
					kept = append(kept, r)
				}
			}
			yield(kept)
		})
	})
}

// ownCallsIn is ownCalls of a slice the caller owns, as sessions.Calls
// hands back: the calls through the gateway are dropped where they lie.
// A copy of the rest was another slice the size of the period's calls,
// live beside cs while it was made: ~435MB on an All page's first read
// on a test Mac's history.
func ownCallsIn(cs []sessions.Call) []sessions.Call {
	n := 0
	for i := range cs {
		if !viaGateway(cs[i]) {
			if n != i {
				cs[n] = cs[i]
			}
			n++
		}
	}
	clear(cs[n:]) // the strings of the calls dropped
	return cs[:n]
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
	return mergeDirectEach(gw, p, now, func(yield func([]Row)) { directRowsEach(p, now, yield) }, n)
}

// directRowsEach hands yield directRows' rows a chunk at a time, each
// chunk's rows in ledgerMatched's order, and yield keeps none of them.
func directRowsEach(p Period, now time.Time, yield func([]Row)) {
	readCleared()
	since, until := p.Since(now), p.Until(now)
	var logs []sessions.Call
	if LogCalls != nil { // a test's calls, which it may keep
		logs = ownCalls(LogCalls(since))
	} else {
		logs = ownCallsIn(sessions.Calls(since))
	}
	others := sharedRecords(since)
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
	directLedgerEach(since, until, logs, others, matched, actors, compactions, yield)
}

// directChunk is how many rows directLedgerEach makes at a time.
var directChunk = 1 << 16

// directLedgerEach is ledgerMatched's rows for the calls of logs in the
// range the gateway didn't see (matched, by index in logs) and other
// computers' calls, handed to yield about directChunk rows at a time.
// Made at once, they were a Row for each call of the period, live until
// the summing was done: ~536MB on a Month page's first read on a test
// Mac's history, half the read's peak. A chunk is cut by the rows it
// makes, not the calls it spans, so the calls out of range cost a time
// check, and each chunk's ledgerMatched setup (prices, Codex's
// identities) is paid a few times a read, not once every few thousand
// calls. A chunk's rows are in ledgerMatched's order (newest first), the
// chunks in logs' order.
func directLedgerEach(since, until time.Time, logs []sessions.Call, others []SharedCall, matched map[int]bool, actors map[int]string, compactions map[int]*bool, yield func([]Row)) {
	cuts := []int{0}
	for i, n := 0, 0; i < len(logs); i++ {
		if c := logs[i].Time; (!since.IsZero() && c.Before(since)) || after(until, c) || matched[i] {
			continue
		}
		if n++; n == directChunk && i+1 < len(logs) {
			cuts, n = append(cuts, i+1), 0
		}
	}
	cuts = append(cuts, len(logs))
	// each map's keys go to their chunk's map once, by the chunk's index
	chunk := func(i int) int { k, _ := slices.BinarySearch(cuts, i+1); return k - 1 }
	m, a, c := make([]map[int]bool, len(cuts)-1), make([]map[int]string, len(cuts)-1), make([]map[int]*bool, len(cuts)-1)
	for i, v := range matched {
		if k := chunk(i); v && k >= 0 && k < len(m) {
			if m[k] == nil {
				m[k] = map[int]bool{}
			}
			m[k][i-cuts[k]] = true
		}
	}
	for i, v := range actors {
		if k := chunk(i); k >= 0 && k < len(a) {
			if a[k] == nil {
				a[k] = map[int]string{}
			}
			a[k][i-cuts[k]] = v
		}
	}
	for i, v := range compactions {
		if k := chunk(i); k >= 0 && k < len(c) {
			if c[k] == nil {
				c[k] = map[int]*bool{}
			}
			c[k][i-cuts[k]] = v
		}
	}
	for k := range len(cuts) - 1 {
		var oth []SharedCall
		if k == 0 {
			oth = others
		}
		rows, _, _, _ := ledgerMatched(since, until, Filter{}, nil, logs[cuts[k]:cuts[k+1]], oth, m[k], nil, a[k], c[k])
		m[k], a[k], c[k] = nil, nil, nil
		yield(rows)
	}
}

func direct(p Period, now time.Time, rows []Row) Summary {
	return directEach(p, now, func(yield func([]Row)) { yield(rows) })
}

// directEach is direct of the rows each hands its yield.
func directEach(p Period, now time.Time, each func(yield func([]Row))) Summary {
	s := Summary{Period: p, Since: p.Since(now), Bucket: "day", Agents: []Group{}, Models: []Group{}, ProviderKeys: []Group{}, Accounts: []Group{}, CallerKeys: []Group{}, Sessions: []Group{}, Series: []Point{}}
	s.Period = p.shown()
	until := p.Until(now)
	agents, models, accounts, sessions := map[string]*Group{}, map[string]*Group{}, map[string]*Group{}, map[string]*Group{}
	// each row counted once, and its sum added to its groups' in place,
	// as mergeDirectEach's
	own := ownRates{}
	put := func(m map[string]*Group, k string, g Group, d *Totals) {
		if m[k] == nil {
			m[k] = &g
		}
		own.plus(&m[k].Totals, d)
	}
	alias := provider.UsageAlias() // each row priced by its own id already
	each(func(rows []Row) {
		for _, r := range rows {
			if r.Source != "log" || r.IsRejected() || r.Time.Before(s.Since) || after(until, r.Time) {
				continue
			}
			var d Totals
			d.addRow(r)
			own.plus(&s.Totals, &d)
			id := ReportedAs(r.Agent)
			put(agents, id, Group{ID: id}, &d)
			if a := agents[id]; r.Time.After(a.Last) {
				a.Last = r.Time
			}
			key, model := pickedKey(r.Provider, r.Model, r.Served, alias)
			put(models, key, Group{ID: key, Provider: r.Provider, Model: model}, &d)
			if who := r.Account(); who != "" {
				put(accounts, r.Provider+"@"+who, Group{ID: r.Provider + "@" + who, Provider: r.Provider, Account: who}, &d)
			}
			if r.Session != "" {
				put(sessions, id+"|"+r.Session, Group{ID: r.Session, Agent: id}, &d)
			}
		}
	})
	own.done()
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
	return mergeDirectEach(gw, p, now, func(yield func([]Row)) { yield(rows) }, n)
}

// mergeDirectEach is mergeDirect of the rows each hands its yield, read
// once as they come: none is kept.
func mergeDirectEach(gw Summary, p Period, now time.Time, each func(yield func([]Row)), n int) Summary {
	from, until := p.Since(now), p.Until(now)
	// the rows are read where they lie: a copy of those in the period was
	// as large as the whole history on All, at every poll
	merged := func(r *Row) bool {
		return r.Source == "log" && !r.IsRejected() && !r.Time.Before(from) && !after(until, r.Time)
	}
	var firstDirect time.Time
	some := false
	s := cloneSummary(gw)
	// All's timeline starts at its first call, the agents' own included,
	// known only once every row is read: its rows are summed by calendar
	// day, which every one of its buckets (a day, a week from a Monday) is
	// made of, and the days put in the buckets at the end
	all := p.shown() == All
	var days map[int32]*Totals
	if all {
		days = map[int32]*Totals{}
	}
	loc := now.Location()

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
	// a row is counted once (addRow), and its sum added to each group it is
	// in, their Rates counted in place: each group's addRow made the group
	// a new Rates for every row, its histograms copied (~0.8GB on an All
	// page's first read on a test Mac's history)
	own := ownRates{}
	// a Group is made only for a key not seen yet: taking g's address made
	// one on the heap for every row and every list
	put := func(m map[string]*Group, k string, g Group, d *Totals) bool {
		p := m[k]
		added := p == nil
		if added {
			p = new(Group)
			*p = g
			m[k] = p
		}
		own.plus(&p.Totals, d)
		return added
	}

	alias := provider.UsageAlias()
	extraSessions := 0
	// the account and session keys are built in kb and looked up as they are
	// (m[string(kb)] makes no string); one is kept only for a new key
	var kb []byte
	putKey := func(m map[string]*Group, a string, sep byte, b string, d *Totals, g Group) bool {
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
		own.plus(&p.Totals, d)
		return added
	}
	each(func(rows []Row) {
		for k := range rows {
			if !merged(&rows[k]) {
				continue
			}
			r := rows[k]
			some = true
			if firstDirect.IsZero() || r.Time.Before(firstDirect) {
				firstDirect = r.Time
			}
			var d Totals
			d.addRow(r)
			own.plus(&s.Totals, &d)
			t := r.Time.In(loc)
			if all {
				day := int32(t.Year())<<9 | int32(t.Month())<<5 | int32(t.Day())
				if days[day] == nil {
					days[day] = &Totals{}
				}
				own.plus(days[day], &d)
			} else if i := bucketIndex(s.Bucket, s.Since, t); i >= 0 && i < len(s.Series) {
				own.plus(&s.Series[i].Totals, &d)
			}
			id := ReportedAs(r.Agent)
			put(agents, id, Group{ID: id}, &d)
			if a := agents[id]; r.Time.After(a.Last) {
				a.Last = r.Time
			}
			key, model := pickedKey(r.Provider, r.Model, r.Served, alias)
			put(models, key, Group{ID: key, Provider: r.Provider, Model: model}, &d)
			if who := r.Account(); who != "" {
				putKey(accounts, r.Provider, '@', who, &d, Group{Provider: r.Provider, Account: who})
			}
			if r.Session != "" {
				if putKey(sessions, id, '|', r.Session, &d, Group{ID: r.Session, Agent: id}) {
					extraSessions++
				}
			}
		}
	})
	if !some {
		return gw
	}
	own.done()
	if all {
		if !firstDirect.IsZero() && (gw.Calls == 0 || firstDirect.In(loc).Before(gw.Since)) {
			since, bucket, pts := timeline(All, now, firstDirect)
			for _, pt := range s.Series {
				if pt.Calls == 0 {
					continue
				}
				if i := bucketIndex(bucket, since, pt.Time.In(loc)); i >= 0 && i < len(pts) {
					pts[i].Totals.Plus(pt.Totals)
				}
			}
			s.Since, s.Bucket, s.Series = since, bucket, pts
		}
		for d, t := range days {
			day := time.Date(int(d>>9), time.Month(d>>5&15), int(d&31), 0, 0, 0, 0, loc)
			if i := bucketIndex(s.Bucket, s.Since, day); i >= 0 && i < len(s.Series) {
				s.Series[i].Totals.Plus(*t)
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
