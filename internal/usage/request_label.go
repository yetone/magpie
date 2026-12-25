package usage

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// In tells whether a call is of the sessions a reader picked by its label:
// its agent and the session it names. It is no field of Filter, which keys
// the pages kept, and this file is no part of rowSource: a label changes no
// row, so the index of every call stays as it is.
type In func(agent, session string) bool

// PageOfSessions is QueryPageContext over the calls of the sessions in is
// true of alone: the page, its sums, its chart and its shares are of them.
// It reads the rows of the period from the same blocks as the page with no
// label and keeps no page of its own.
func PageOfSessions(ctx context.Context, p Period, f Filter, offset, limit int, in In) (RequestPage, error) {
	let, err := queryTurn(ctx)
	if err != nil {
		return RequestPage{}, err
	}
	defer let()
	return pageOfSessions(p, f, offset, limit, in), nil
}

// HeatmapOfSessions is HeatmapOfContext over the calls of the sessions in is
// true of alone.
func HeatmapOfSessions(ctx context.Context, f Filter, in In) (Heatmap, error) {
	f.Day = ""
	p, err := PageOfSessions(ctx, heatmapPeriod, f, 0, 1, in)
	if err != nil {
		return Heatmap{}, err
	}
	return cmp.Or(p.Heat, &Heatmap{Days: []Day{}}).clone(), nil
}

// clone is h with a list of its own days.
func (h *Heatmap) clone() Heatmap {
	out := *h
	out.Days = append([]Day{}, h.Days...)
	return out
}

// RowsOfSessions is rows, a CSV's, of the sessions in is true of alone.
func RowsOfSessions(rows []Row, in In) []Row {
	if in == nil {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r Row) bool { return r.Session == "" || !in(r.Agent, r.Session) })
}

func pageOfSessions(p Period, f Filter, offset, limit int, in In) RequestPage {
	if limit <= 0 {
		limit = 100
	}
	limit, offset = min(limit, 500), max(0, offset)
	if f.Zone == time.Local {
		f.Zone = nil
	}
	now := Clock().In(f.loc())
	all := sessionRows(p, now, in)
	counted := all
	counted.Rows = slices.DeleteFunc(slices.Clone(all.Rows), func(r Row) bool { return r.IsProbe() })
	out := pageFromLedgerAt(p, f, offset, limit, counted, now)
	if len(counted.Rows) == len(all.Rows) {
		return out
	}
	// what magpie sent on its own (a tool call it ran for the session) is
	// listed and counted in no total, as on the page with no label
	listed := all.Filtered(f).Rows
	tools := mcpTally{}
	for i := range all.Rows {
		if k := PurposeOf(all.Rows[i].Kind); !slices.Contains(out.Purposes, k) {
			out.Purposes = append(out.Purposes, k)
		}
	}
	slices.Sort(out.Purposes)
	if f.picksMCP() {
		for i := range listed {
			if listed[i].Kind == KindMCP {
				tools.add(&listed[i])
			}
		}
		out.Tools = tools.list(toolsEnd(p.Until(now), now), f.Day != "")
	}
	offset = min(offset, len(listed))
	out.Total, out.Rows = len(listed), listed[offset:min(len(listed), offset+limit)]
	return out
}

// sessionRows is the ledger of a period with in's calls alone, newest first.
func sessionRows(p Period, now time.Time, in In) Ledgered {
	rows := []Row{}
	keep := func(r *Row) bool { return r.Session != "" && in(r.Agent, r.Session) }
	if LogCalls != nil { // a synthetic log, in tests
		rows = RowsOfSessions(LedgerOfAt(p, Filter{}, now).Rows, in)
	} else {
		readCleared()
		st := readRequestState(now)
		shared := &requestCache
		shared.Lock()
		shared.keepWhileAsked()
		shared.adopt(st)
		idx := shared.private()
		shared.Unlock()
		b := readRequestBlocks(idx, st, p, now, time.Time{}, sessions.ReadCallSource, true)
		defer b.priced.release() // on a panic too
		func() {
			defer holdBigBuild(b.gateways, b.chunks, b.others)()
			ps := pairRows(p, now, b.gateways, b.chunks, b.others, st.codexIdentities)
			lent := lentRows()
			defer lent.release()
			var r Row
			for _, c := range ps.all {
				ps.visitChunk(&lent, c, &r, func(_ timedRef, r *Row) {
					if keep(r) && (Filter{}).keepsRow(r) {
						own := *r // its words are the block's, lent until the next one
						ownStrings(reflect.ValueOf(&own).Elem())
						rows = append(rows, own)
					}
				})
			}
		}()
		shared.Lock()
		if shared.keep(idx, b.on) {
			shared.noteBuilt(b)
			shared.trim(requestCacheBytes)
		}
		shared.Unlock()
		slices.SortStableFunc(rows, func(a, b Row) int { return b.Time.Compare(a.Time) })
	}
	out := Ledgered{Rows: rows, Agents: []string{}, Providers: []string{}}
	for i := range rows {
		r := &rows[i]
		if a := ReportedAs(r.Agent); !slices.Contains(out.Agents, a) {
			out.Agents = append(out.Agents, a)
		}
		if r.Provider != "" && !slices.Contains(out.Providers, r.Provider) {
			out.Providers = append(out.Providers, r.Provider)
		}
		if !r.IsRejected() && !r.IsProbe() {
			out.Sum.addRow(*r)
		}
	}
	slices.Sort(out.Agents)
	slices.Sort(out.Providers)
	return out
}
