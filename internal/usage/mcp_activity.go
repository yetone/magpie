package usage

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// MCPActivity is how the MCP tool calls magpie saw went over a period:
// the Library's MCP page counts each server's calls from it, and its
// activity view draws it (the owner, 11-27: each server's calls on the
// MCP page, and a way into how its servers and tools are doing). Only a
// call that passes through magpie is seen: the MCP router's and magpie's
// own servers'. A server an agent runs from its own config is called
// with no word to magpie, so it has no calls here, which is not zero.
type MCPActivity struct {
	Period string `json:"period"`
	// Starts are the buckets' starts, oldest first: hours over a day,
	// local days over a week or a month. A series has one count a bucket.
	Starts []time.Time `json:"starts"`
	Bucket string      `json:"bucket"` // "hour" or "day"
	Until  time.Time   `json:"until"`
	MCPStats
	// PrevCalls is the calls of the period as long just before, for how
	// this one compares; PrevFailed its failures.
	PrevCalls  int                 `json:"prev_calls"`
	PrevFailed int                 `json:"prev_failed"`
	Servers    []MCPServerActivity `json:"servers"`
	Agents     []MCPAgentCalls     `json:"agents"`
	// Failures are the period's failed calls, one entry a server, tool
	// and message, the one failed last first: a tool that fails the same
	// way all week is one line with its count, not a page of copies.
	Failures []MCPFailure `json:"failures"`
}

// MCPStats is a server's, a tool's or the period's calls.
type MCPStats struct {
	Calls  int       `json:"calls"`
	Failed int       `json:"failed"`
	P50    int64     `json:"p50"` // milliseconds a call took, the median
	P95    int64     `json:"p95"`
	Last   time.Time `json:"last,omitzero"`
	Series []int     `json:"series"`
	// FailedSeries is the failed calls a bucket.
	FailedSeries []int `json:"failed_series"`
}

// MCPServerActivity is one server's calls, and its tools'.
type MCPServerActivity struct {
	Name string `json:"name"`
	MCPStats
	Tools []MCPToolActivity `json:"tools"`
}

// MCPToolActivity is one tool's calls, under the name the server gives
// it (the router's server__tool without its server's part).
type MCPToolActivity struct {
	Name string `json:"name"`
	MCPStats
	LastError   string    `json:"last_error,omitempty"`
	LastErrorAt time.Time `json:"last_error_at,omitzero"`
}

// MCPAgentCalls is how many calls one agent made.
type MCPAgentCalls struct {
	Agent  string `json:"agent"`
	Calls  int    `json:"calls"`
	Failed int    `json:"failed"`
}

// MCPFailure is the calls of one tool that failed with one message.
type MCPFailure struct {
	Server string    `json:"server"`
	Tool   string    `json:"tool"`
	Error  string    `json:"error"`
	Count  int       `json:"count"`
	Last   time.Time `json:"t"`
	// Calls are the last of them, the newest first (mcpFailedCallsKept).
	Calls []MCPCall `json:"calls"`
}

// MCPCall is one failed call: when, who made it and how long it took.
type MCPCall struct {
	Time   time.Time `json:"t"`
	Agent  string    `json:"agent,omitempty"`
	Millis int64     `json:"ms"`
}

// mcpFailuresKept is how many failures the activity lists, and
// mcpFailedCallsKept how many of each one's calls.
const (
	mcpFailuresKept    = 20
	mcpFailedCallsKept = 8
)

// MCPPeriods are the periods MCPActivityOf reads, the first the default.
var MCPPeriods = []string{"7d", "24h", "30d"}

// mcpBuckets are a period's buckets' starts at now, in now's zone, and
// one past the last: whole hours over a day, local days (a day of 23 or
// 25 hours across a clock change included) otherwise.
func mcpBuckets(period string, now time.Time) (starts []time.Time, bucket string) {
	if period == "24h" {
		h := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())
		for i := 23; i >= -1; i-- {
			starts = append(starts, h.Add(-time.Duration(i)*time.Hour))
		}
		return starts, "hour"
	}
	n := 7
	if period == "30d" {
		n = 30
	}
	for i := n - 1; i >= -1; i-- {
		starts = append(starts, time.Date(now.Year(), now.Month(), now.Day()-i, 0, 0, 0, 0, now.Location()))
	}
	return starts, "day"
}

// mcpToolName is a call's tool under its server's own name: the router
// calls it <server>__<tool> (hubNamed), magpie's own servers by the name
// alone.
func mcpToolName(server, called string) string {
	if server == "" {
		return called
	}
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, server)
	if rest, ok := strings.CutPrefix(called, safe+"__"); ok && rest != "" {
		return rest
	}
	return called
}

// mcpAcc adds up one server's, tool's or the period's calls.
type mcpAcc struct {
	MCPStats
	ms []int64
}

func newMCPAcc(n int) *mcpAcc {
	return &mcpAcc{MCPStats: MCPStats{Series: make([]int, n), FailedSeries: make([]int, n)}}
}

func (a *mcpAcc) add(r *Record, at int) {
	a.Calls++
	a.Series[at]++
	if r.Error != "" {
		a.Failed++
		a.FailedSeries[at]++
	}
	a.ms = append(a.ms, r.Millis)
	if r.Time.After(a.Last) {
		a.Last = r.Time
	}
}

// done is the stats with the latencies' median and 95th percentile, by
// nearest rank.
func (a *mcpAcc) done() MCPStats {
	s := a.MCPStats
	if len(a.ms) > 0 {
		slices.Sort(a.ms)
		rank := func(p float64) int64 {
			i := int(p*float64(len(a.ms))+0.999999) - 1
			return a.ms[min(max(i, 0), len(a.ms)-1)]
		}
		s.P50, s.P95 = rank(.5), rank(.95)
	}
	return s
}

func byCalls(a, b MCPStats, an, bn string) int {
	return cmp.Or(cmp.Compare(b.Calls, a.Calls), cmp.Compare(an, bn))
}

// MCPActivityOf is the MCP tool calls of period ("24h", "7d", "30d";
// another reads as the first of MCPPeriods) up to now, from the log's
// probes' lane, where the calls are kept (SourceMCP).
func MCPActivityOf(period string, now time.Time) MCPActivity {
	if !slices.Contains(MCPPeriods, period) {
		period = MCPPeriods[0]
	}
	edges, bucket := mcpBuckets(period, now)
	n := len(edges) - 1
	since, until := edges[0], edges[n]
	// the period as long before since, for the comparison
	prevSince := since.Add(-until.Sub(since))
	out := MCPActivity{Period: period, Starts: edges[:n], Bucket: bucket, Until: until}
	total := newMCPAcc(n)
	type lastErr struct {
		at  time.Time
		msg string
	}
	type server struct {
		acc   *mcpAcc
		tools map[string]*mcpAcc
		errs  map[string]lastErr
	}
	servers := map[string]*server{}
	agents := map[string]*MCPAgentCalls{}
	failures := map[[3]string]*MCPFailure{}
	eachProbe(readLogSnapshot().probes, prevSince, func(r Record, _ int64) {
		// up to now: a call stamped later (another clock) is not yet
		if r.Source != SourceMCP || r.Time.Before(prevSince) || r.Time.After(now) {
			return
		}
		if r.Time.Before(since) {
			out.PrevCalls++
			if r.Error != "" {
				out.PrevFailed++
			}
			return
		}
		// the bucket it falls in: the last start not after it
		at, found := slices.BinarySearchFunc(edges[:n], r.Time, func(e, t time.Time) int { return e.Compare(t) })
		if !found {
			at--
		}
		at = min(max(at, 0), n-1)
		name := r.Host
		s := servers[name]
		if s == nil {
			s = &server{acc: newMCPAcc(n), tools: map[string]*mcpAcc{}, errs: map[string]lastErr{}}
			servers[name] = s
		}
		tool := mcpToolName(name, r.Requested)
		tl := s.tools[tool]
		if tl == nil {
			tl = newMCPAcc(n)
			s.tools[tool] = tl
		}
		total.add(&r, at)
		s.acc.add(&r, at)
		tl.add(&r, at)
		ag := agents[r.Agent]
		if ag == nil {
			ag = &MCPAgentCalls{Agent: r.Agent}
			agents[r.Agent] = ag
		}
		ag.Calls++
		if r.Error != "" {
			ag.Failed++
			if e, ok := s.errs[tool]; !ok || !r.Time.Before(e.at) {
				s.errs[tool] = lastErr{r.Time, r.Error}
			}
			k := [3]string{name, tool, r.Error}
			f := failures[k]
			if f == nil {
				f = &MCPFailure{Server: name, Tool: tool, Error: r.Error}
				failures[k] = f
			}
			f.Count++
			if r.Time.After(f.Last) {
				f.Last = r.Time
			}
			f.Calls = append(f.Calls, MCPCall{Time: r.Time, Agent: r.Agent, Millis: r.Millis})
		}
	})
	out.MCPStats = total.done()
	for name, s := range servers {
		sa := MCPServerActivity{Name: name, MCPStats: s.acc.done()}
		for tn, tl := range s.tools {
			ta := MCPToolActivity{Name: tn, MCPStats: tl.done()}
			if e, ok := s.errs[tn]; ok {
				ta.LastError, ta.LastErrorAt = e.msg, e.at
			}
			sa.Tools = append(sa.Tools, ta)
		}
		slices.SortFunc(sa.Tools, func(a, b MCPToolActivity) int { return byCalls(a.MCPStats, b.MCPStats, a.Name, b.Name) })
		out.Servers = append(out.Servers, sa)
	}
	slices.SortFunc(out.Servers, func(a, b MCPServerActivity) int { return byCalls(a.MCPStats, b.MCPStats, a.Name, b.Name) })
	for _, a := range agents {
		out.Agents = append(out.Agents, *a)
	}
	slices.SortFunc(out.Agents, func(a, b MCPAgentCalls) int {
		return cmp.Or(cmp.Compare(b.Calls, a.Calls), cmp.Compare(a.Agent, b.Agent))
	})
	out.Failures = []MCPFailure{}
	for _, f := range failures {
		slices.SortStableFunc(f.Calls, func(a, b MCPCall) int { return b.Time.Compare(a.Time) })
		f.Calls = slices.Clip(f.Calls[:min(len(f.Calls), mcpFailedCallsKept)])
		out.Failures = append(out.Failures, *f)
	}
	slices.SortFunc(out.Failures, func(a, b MCPFailure) int {
		return cmp.Or(b.Last.Compare(a.Last), cmp.Compare(b.Count, a.Count), cmp.Compare(a.Server, b.Server), cmp.Compare(a.Tool, b.Tool), cmp.Compare(a.Error, b.Error))
	})
	if len(out.Failures) > mcpFailuresKept {
		out.Failures = out.Failures[:mcpFailuresKept]
	}
	if out.Servers == nil {
		out.Servers = []MCPServerActivity{}
	}
	if out.Agents == nil {
		out.Agents = []MCPAgentCalls{}
	}
	return out
}
