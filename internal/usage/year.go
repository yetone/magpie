package usage

import (
	"context"
	"strings"
	"time"
)

// YearDay keeps only the totals the year in review draws. The three
// sources count calls in order through magpie, local, and reported.
type YearDay struct {
	Calls      int     `json:"calls"`
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cacheRead"`
	CacheWrite int     `json:"cacheWrite"`
	Cost       float64 `json:"cost"`
	Unpriced   int     `json:"unpriced"`
	Priced     int     `json:"priced"`
	Sources    [3]int  `json:"sources"`
	MCP        int     `json:"mcp"`
}

// YearCount is the part of a monthly share needed for the three rankings.
type YearCount struct {
	Calls, Tokens, Cache int
}

// YearShares holds each member's counts across the same twelve months.
// The keys are ledger IDs and never go to the poster.
type YearShares map[string]*[12]YearCount

// YearTools counts MCP calls (including failures), apart from model calls.
type YearTools struct {
	Calls   int `json:"calls"`
	Failed  int `json:"failed"`
	Servers int `json:"servers"`
	Tools   int `json:"tools"`
}

// YearLedger is a single read of a year's calls, without retaining the rows.
type YearLedger struct {
	Daily     []YearDay  `json:"daily"`
	Models    YearShares `json:"-"`
	Agents    YearShares `json:"-"`
	Providers YearShares `json:"-"`
	Via       struct {
		YearTools
		Months [12]YearTools `json:"months"`
	} `json:"via"`
}

func (s YearShares) add(id string, month int, delta YearCount) {
	months := s[id]
	if months == nil {
		months = new([12]YearCount)
		s[strings.Clone(id)] = months
	}
	v := &months[month]
	v.Calls += delta.Calls
	v.Tokens += delta.Tokens
	v.Cache += delta.Cache
}

func (m mcpTally) yearTools() YearTools {
	servers := map[string]bool{}
	t := YearTools{Tools: len(m)}
	for _, item := range m {
		servers[item.Server] = true
		t.Calls += item.Calls
		t.Failed += item.Failed
	}
	t.Servers = len(servers)
	return t
}

// YearThrough uses one pairing for all dates and both cache choices. Asking
// for a page per month would pair the same sessions twelve times, and a
// refresh in between could make the months disagree with the total. When
// supplied, route sees the final gateway calls of that same read, with
// the zero-based day in the reader's calendar. The record is lent.
func YearThrough(ctx context.Context, through time.Time, route func(int, Record)) (YearLedger, error) {
	let, err := queryTurn(ctx)
	if err != nil {
		return YearLedger{}, err
	}
	defer let()
	out := YearLedger{
		Daily:  make([]YearDay, through.YearDay()),
		Models: YearShares{}, Agents: YearShares{}, Providers: YearShares{},
	}
	first := time.Date(through.Year(), 1, 1, 0, 0, 0, 0, through.Location())
	p, ok := RangeOf(first.Format(time.DateOnly), through.Format(time.DateOnly))
	if !ok {
		return out, nil
	}
	zone := through.Location()
	now := Clock().In(zone)
	keys := newKeyer()
	keep := keptStrings{}
	all := mcpTally{}
	var months [12]mcpTally
	calls := 0
	add := func(r *Row) {
		at := r.Time.In(zone)
		if at.Year() != through.Year() || at.YearDay() > len(out.Daily) || !(Filter{}).keepsRow(r) {
			return
		}
		day := &out.Daily[at.YearDay()-1]
		month := int(at.Month()) - 1
		if r.Kind == KindMCP && r.IsProbe() {
			if months[month] == nil {
				months[month] = mcpTally{}
			}
			months[month].add(r)
			all.add(r)
			day.MCP++
		}
		if r.IsProbe() || r.IsRejected() {
			return
		}
		// A handed-on attempt can cost money and tokens, but the last
		// attempt is the one counted as the request (Totals.count).
		delta := YearCount{Tokens: r.Input + r.Output, Cache: r.CacheRead + r.CacheWrite}
		if !r.HandedOn {
			calls++
			delta.Calls = 1
			day.Calls++
			switch SourceOf(*r) {
			case SourceSession:
				day.Sources[1]++
			case SourceReported:
				day.Sources[2]++
			default:
				day.Sources[0]++
				if route != nil && r.Requested != "" {
					route(at.YearDay()-1, r.Record.forYearPrice(keep))
				}
			}
		}
		day.Input += r.Input
		day.Output += r.Output
		day.CacheRead += r.CacheRead
		day.CacheWrite += r.CacheWrite
		if r.Priced {
			day.Priced++
			day.Cost += r.Cost
		} else if r.billable() {
			day.Unpriced++
		}
		// keyer caches the original spellings too, beyond this block.
		if _, exists := keys.models[r.Model]; !exists {
			r.Model = strings.Clone(r.Model)
		}
		out.Models.add(keys.key(r, "model"), month, delta)
		out.Agents.add(r.Agent, month, delta)
		out.Providers.add(r.Provider, month, delta)
	}
	if LogCalls != nil {
		rows := LedgerOfAt(p, Filter{}, now).Rows
		for i := range rows {
			add(&rows[i])
		}
	} else {
		visitIndexedRows(ctx, p, now, add)
	}
	if err := ctx.Err(); err != nil {
		return YearLedger{}, err
	}
	if err := NotCounted(calls); err != nil {
		return YearLedger{}, err
	}
	out.Via.YearTools = all.yearTools()
	for i, m := range months {
		out.Via.Months[i] = m.yearTools()
	}
	return out, nil
}

// The request index lends a block's text only until the next block.
// Keep just the fields a group lookup and Pricer can use as cache keys,
// once per spelling, even for a year with millions of calls.
func (r Record) forYearPrice(keep keptStrings) Record {
	r.Requested = keep.of(r.Requested)
	r.Provider, r.pricedAs = keep.of(r.Provider), keep.of(r.pricedAs)
	r.Model, r.Served = keep.of(r.Model), keep.of(r.Served)
	r.Effort, r.ProviderKeyID = keep.of(r.Effort), keep.of(r.ProviderKeyID)
	r.SessionProvider, r.Endpoint = keep.of(r.SessionProvider), keep.of(r.Endpoint)
	r.TierSent, r.TierServed = keep.of(r.TierSent), keep.of(r.TierServed)
	return r
}
