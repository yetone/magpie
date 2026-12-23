package sessions

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// ExternalModel and ExternalSession are read-only session projections from a
// request ledger such as the gateway. They intentionally carry no file or
// resume capability.
type ExternalModel struct {
	Model string
	Tokens
	Cost   float64
	Priced bool
}
type ExternalSession struct {
	Agent, ID   string
	Title       string // what it was first asked (GatewayTitle); its id when ""
	Start, Last time.Time
	Models      []ExternalModel
	Daily       []ExternalDayUsage
	Tokens
	Cost     float64
	Unpriced int
}

// MergeExternal adds external sessions to a file-backed listing. Native
// sessions win on the exact Agent+ID identity and external entries are kept
// read-only (no file of the agent's to resume or open) with a gateway transcript
// reader; magpie's own record of one is deleted by DeleteGateway.
func MergeExternal(native []Session, external []ExternalSession) []Session {
	added := externalAdded(native, external)
	out := make([]Session, len(native), len(native)+len(added))
	copy(out, native)
	out = append(out, added...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}

// MergedOrder is the order MergeExternal(native, external) lists its
// sessions in, at most limit of them, without making that list: i for
// native[i] and ^i for external[i], of which there are n and last(i) is the
// last moment. external holds none of native's sessions and no nameless
// one, as usage.GatewayBeside gives them. The Sessions page's poll copied
// every session into the merged list, then into its own rows.
func MergedOrder(native []Session, n int, last func(i int) time.Time, limit int) []int32 {
	mine := newestFirst(len(native), func(i int) time.Time { return native[i].Last })
	added := newestFirst(n, last)
	at := func(order []int32, i int) int {
		if order == nil {
			return i
		}
		return int(order[i])
	}
	out := make([]int32, 0, min(limit, len(native)+n))
	// a merge of the two, natives first among equals, as SliceStable over
	// native then added gives
	i, j := 0, 0
	for len(out) < limit && (i < len(native) || j < n) {
		if j < n && (i == len(native) || last(at(added, j)).After(native[at(mine, i)].Last)) {
			out, j = append(out, int32(^at(added, j))), j+1
		} else {
			out, i = append(out, int32(at(mine, i))), i+1
		}
	}
	return out
}

// newestFirst is the order that puts n moments newest first, equals as
// they were; nil when they are in it already, as a listing's are.
func newestFirst(n int, last func(i int) time.Time) []int32 {
	sorted := true
	for i := 1; i < n && sorted; i++ {
		sorted = !last(i).After(last(i - 1))
	}
	if sorted {
		return nil
	}
	order := make([]int32, n)
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortStableFunc(order, func(a, b int32) int { return last(int(b)).Compare(last(int(a))) })
	return order
}

// externalAdded are the external sessions MergeExternal adds to native, in
// external's order.
func externalAdded(native []Session, external []ExternalSession) []Session {
	// keyed by the pair: the set grown an append at a time was ~200 MB in
	// 80s of polls (#2278)
	type agentID struct{ agent, id string }
	seen := make(map[agentID]struct{}, len(native))
	for _, s := range native {
		for _, k := range GatewayKeys(s) {
			if agent, id, ok := strings.Cut(k, "|"); ok {
				seen[agentID{agent, id}] = struct{}{}
			}
		}
	}
	var not []ExternalSession
	for _, e := range external {
		if _, dup := seen[agentID{e.Agent, e.ID}]; !dup {
			not = append(not, e)
		}
	}
	return externalSessions(not)
}

// externalSessions are external's sessions as a list shows them, those
// with an agent and an id, in external's order.
func externalSessions(external []ExternalSession) []Session {
	names := desktopExternalTitles(external)
	var out []Session
	for _, e := range external {
		if e.Agent == "" || e.ID == "" {
			continue
		}
		out = append(out, externalSession(e, names))
	}
	return out
}

// externalSession is e as a list shows it; names are
// desktopExternalTitles'.
func externalSession(e ExternalSession, names map[string]string) Session {
	return ExternalRow(e, names, make([]Model, 0, len(e.Models)))
}

// ExternalRow is e as a list shows it, named from names (ExternalNames),
// its models in models' room.
func ExternalRow(e ExternalSession, names map[string]string, models []Model) Session {
	name := ""
	if len(names) > 0 {
		var room [96]byte
		name = names[string(append(append(append(room[:0], e.Agent...), '|'), e.ID...))]
	}
	s := Session{ReadOnly: true, Gateway: true, Transcript: true, Agent: e.Agent, ID: e.ID, Title: cmp.Or(name, e.Title, e.ID), Start: e.Start, Last: e.Last, Models: models[:0], Unpriced: e.Unpriced}
	for _, m := range e.Models {
		s.Models = append(s.Models, Model{Model: m.Model, Tokens: m.Tokens, Cost: m.Cost, Priced: m.Priced})
		s.Tokens.add(m.Tokens)
	}
	s.Cost = e.Cost
	return s
}

// desktopExternalTitles are the names an app saved for its sessions among
// external, by Agent|ID: Claude Desktop's (DesktopTitles), PI-Desktop's
// (PIDesktopTitles, #1967) and Orca's (orcaTitlesFor). They come before the
// gateway's recorded first prompt.
func desktopExternalTitles(external []ExternalSession) map[string]string {
	return ExternalNames(len(external), func(i int) (string, string) { return external[i].Agent, external[i].ID })
}

// ExternalNames are desktopExternalTitles of n sessions, who(i) being the
// i'th's agent and id.
func ExternalNames(n int, who func(i int) (agent, id string)) map[string]string {
	var ids, pi, orca []string
	// Orca's names are asked for by a key made for each: only where there
	// are some
	path, mask := OrcaTitleDBPath(), orcaMask()
	for i := range n {
		agent, id := who(i)
		if agent == "claude-desktop" {
			ids = append(ids, id)
		} else if isPIDesktop(agent) {
			pi = append(pi, id)
		} else if path != "" && orcaAgentBit(agent)&mask != 0 {
			orca = append(orca, agent+":"+id)
		}
	}
	out := map[string]string{}
	for id, name := range DesktopTitles(ids) {
		out["claude-desktop|"+id] = name
	}
	if len(pi) > 0 {
		names := PIDesktopTitles(pi)
		for i := range n {
			if agent, id := who(i); isPIDesktop(agent) && names[id] != "" {
				out[agent+"|"+id] = names[id]
			}
		}
	}
	for k, n := range orcaTitlesAt(path, orca, mask) {
		agent, id, _ := strings.Cut(k, ":")
		out[agent+"|"+id] = n.name
	}
	return out
}

// MergeExternalStats appends external daily usage and session summaries to a
// Stats snapshot. It is deliberately data-only so callers can keep their own
// source and pricing policy.
type ExternalDayUsage struct {
	Date, Agent, Cwd, Model string
	Tokens
	Cost   float64
	Priced bool
}

// st itself is not written: its Days and Sessions may be kept for the next
// read (keptStats), so what is changed is copied first.
func MergeExternalStats(st Stats, days []ExternalDayUsage, external []ExternalSession) Stats {
	oldFirst, _ := time.ParseInLocation(time.DateOnly, st.From, Local())
	for _, d := range days {
		if d.Date <= st.To && (st.From == "" || d.Date < st.From) {
			st.From = d.Date
		}
	}
	first, _ := time.ParseInLocation(time.DateOnly, st.From, Local())
	if !oldFirst.IsZero() && !first.Equal(oldFirst) {
		// noted, not written into a copy of every session
		st.shift += int(math.Round(oldFirst.Sub(first).Hours() / 24))
	}
	st.Days = slices.Clone(st.Days)
	byDate, own := map[string]int{}, map[int]bool{}
	for i := range st.Days {
		byDate[st.Days[i].Date] = i
	}
	for _, u := range days {
		if u.Date < st.From || u.Date > st.To {
			continue
		}
		i, ok := byDate[u.Date]
		if !ok {
			st.Days = append(st.Days, Day{Date: u.Date, Usage: []Usage{}, Active: []Active{}})
			i = len(st.Days) - 1
			byDate[u.Date], own[i] = i, true
		}
		d := &st.Days[i]
		if !own[i] {
			// a day of st's: its rows are copied before one is added to
			d.Usage, own[i] = slices.Clone(d.Usage), true
		}
		found := false
		for i := range d.Usage {
			if d.Usage[i].Agent == u.Agent && d.Usage[i].Cwd == u.Cwd && d.Usage[i].Model == u.Model {
				d.Usage[i].Tokens.add(u.Tokens)
				d.Usage[i].Cost += u.Cost
				d.Usage[i].Priced = d.Usage[i].Priced && u.Priced
				found = true
				break
			}
		}
		if !found {
			d.Usage = append(d.Usage, Usage{Agent: u.Agent, Cwd: u.Cwd, Model: u.Model, Tokens: u.Tokens, Cost: u.Cost, Priced: u.Priced})
		}
	}
	names := desktopExternalTitles(external)
	// the gateway's go beside Sessions, not into a copy of them (#2278),
	// in a list made once to size: grown a session at a time it was made
	// about five times over, ~9 MB at each start for a few thousand
	st.gateway = slices.Grow(slices.Clip(st.gateway), len(external))
	for _, e := range external {
		if e.ID == "" || e.Agent == "" {
			continue
		}
		s := Summary{Key: e.Agent + ":" + e.ID, Agent: e.Agent, ID: e.ID, Title: cmp.Or(names[e.Agent+"|"+e.ID], e.Title), Gateway: true, Last: e.Last, Tokens: e.Tokens, Cost: e.Cost, Priced: true, Models: []string{}, Days: []int{}}
		perDay := map[int]*summaryDay{}
		for _, u := range e.Daily {
			day, err := time.ParseInLocation(time.DateOnly, u.Date, Local())
			if err != nil {
				continue
			}
			// in Sessions' days, st.shift after the range's
			d := int(math.Round(day.Sub(first).Hours()/24)) - st.shift
			if first.IsZero() || u.Date < st.From || u.Date > st.To {
				continue
			}
			pd := perDay[d]
			if pd == nil {
				pd = &summaryDay{day: d}
				perDay[d] = pd
				s.Days = append(s.Days, d)
			}
			pd.output += u.Output
		}
		sort.Ints(s.Days)
		for _, d := range s.Days {
			s.perDay = append(s.perDay, *perDay[d])
		}
		for _, m := range e.Models {
			s.Models = append(s.Models, m.Model)
			s.Priced = s.Priced && m.Priced
		}
		st.gateway = append(st.gateway, s)
	}
	sort.Slice(st.Days, func(i, j int) bool { return st.Days[i].Date < st.Days[j].Date })
	sort.SliceStable(st.gateway, func(i, j int) bool { return st.gateway[i].Last.After(st.gateway[j].Last) })
	// the sessions counted name the gateway's too (linkaww on Discord):
	// Usage › Sessions lists only the keys here, so a session that came
	// through the gateway alone, every one in gateway mode, wasn't listed
	if len(st.gateway) > 0 {
		keys := make([]string, 0, len(st.Sessions)+len(st.gateway))
		st.eachSession(func(s *Summary) { keys = append(keys, s.Key) })
		st.Keys = keys
	}
	return st
}
