package gui

import (
	"sort"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/usage"
)

// sumSavings is groupSaving of each group in dearest for its calls from
// since to until (none past it when until is zero; one stamped ahead of
// the period's end is not in it, #10031); each call it counts is given to
// each, if it is not nil, too: a priced one with its price, cost and
// alone, one of no known price with none (p nil).
func sumSavings(since, until time.Time, dearest map[string]dear, each func(id string, r usage.Record, p *catalog.Price, cost, alone float64)) map[string]groupSaving {
	out := map[string]groupSaving{}
	if len(dearest) == 0 {
		return out
	}
	price := usage.Pricer()
	groupOf := groupsOf{}
	usage.Visit(since, func(r usage.Record) {
		if !until.IsZero() && !r.Time.Before(until) {
			return
		}
		if r.HandedOn || r.IsRejected() || r.Input+r.Output+r.CacheRead+r.CacheWrite == 0 {
			// a try another took over, one never sent, or one that
			// spent nothing (cancelled, refused): no call to weigh
			return
		}
		id, ok := groupOf.of(r.Requested)
		d, dear := dearest[id]
		if !ok || !dear {
			return
		}
		s := out[id]
		s.Member = d.member
		if p := price(r); p != nil {
			cost := r.CostAt(*p)
			alone, own := d.weigh(r, *p)
			if own {
				s.Own++
			}
			s.tally(d.lost(r, *p, cost, alone))
			s.Calls++
			s.Cost += cost
			s.Alone += alone
			if each != nil {
				each(id, r, p, cost, alone)
			}
		} else {
			s.Unpriced++
			if each != nil {
				each(id, r, nil, 0, 0)
			}
		}
		out[id] = s
	})
	return out
}

// savingsWhole is what a reading of every call of the period gives, as it
// was made each time before a reading went on from the last one: what
// savedLocked is held to.
func savingsWhole(now time.Time, p usage.Period) (routingSaving, map[string]*savedProof, map[string]groupSaving) {
	since := p.Since(now)
	dearest := dearMembers(now)
	days := map[string]*daySaved{}
	byGroup := map[string]map[string]*[2]float64{} // id → day → [cost, alone]
	proofs := map[string]*savedProof{}
	first := ""
	per := sumSavings(since, p.Until(now), dearest, func(id string, r usage.Record, pr *catalog.Price, cost, alone float64) {
		proofs[id] = proofs[id].add(r, pr, cost, alone)
		if pr == nil {
			return
		}
		proofs[id].atPeak(r, *pr, dearest[id])
		day := r.Time.In(now.Location()).Format(time.DateOnly)
		d := days[day]
		if d == nil {
			d = &daySaved{Day: day}
			days[day] = d
		}
		d.Cost += cost
		d.Alone += alone
		d.Input = d.Input || dearest[id].lost(r, *pr, cost, alone).MoreInput
		g := byGroup[id]
		if g == nil {
			g = map[string]*[2]float64{}
			byGroup[id] = g
		}
		gd := g[day]
		if gd == nil {
			gd = &[2]float64{}
			g[day] = gd
		}
		gd[0] += cost
		gd[1] += alone
		if first == "" || day < first {
			first = day
		}
	})
	out := routingSaving{Period: string(p), Groups: []groupSaved{}, Days: []daySaved{}}
	for id, s := range per {
		if pr := proofs[id]; pr != nil {
			pr.done(id, p, dearest[id], s)
		}
		out.Cost += s.Cost
		out.Alone += s.Alone
		out.Calls += s.Calls
		out.Unpriced += s.Unpriced
		out.tally(s.dearerCalls)
		if s.Calls > 0 {
			out.Groups = append(out.Groups, groupSaved{ID: id, Name: dearest[id].name, groupSaving: s})
		}
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		a, b := out.Groups[i], out.Groups[j]
		if sa, sb := a.Alone-a.Cost, b.Alone-b.Cost; sa != sb {
			return sa > sb
		}
		return a.ID < b.ID
	})
	// every day from the period's first (all: the first with a call) to
	// today, so the line is drawn over time, not over the days of calls
	start := first
	if !since.IsZero() {
		start = since.In(now.Location()).Format(time.DateOnly)
	}
	if start != "" {
		at, err := time.ParseInLocation(time.DateOnly, start, now.Location())
		today := now.Format(time.DateOnly)
		for ; err == nil; at = at.AddDate(0, 0, 1) {
			day := at.Format(time.DateOnly)
			if day > today {
				break
			}
			if d := days[day]; d != nil {
				out.Days = append(out.Days, *d)
			} else {
				out.Days = append(out.Days, daySaved{Day: day})
			}
		}
	}
	for i := range out.Groups {
		g := &out.Groups[i]
		g.Daily = make([][2]float64, len(out.Days))
		for j, d := range out.Days {
			if v := byGroup[g.ID][d.Day]; v != nil {
				g.Daily[j] = *v
			}
		}
	}
	return out, proofs, per
}
