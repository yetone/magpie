package gui

import (
	"cmp"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/usage"
)

// savedReading is a period's savings as last read, and what the next
// reading goes on from. The log grows by a call or two between one minute
// and the next, and each new one had the whole period's calls read,
// priced and weighed again (~38 ms of CPU and 2 MB a reading of 50,000
// calls, each minute magpie was in use): now the calls of the log's
// settled blocks stay added up, and a reading adds what came after them
// (usage.VisitFrom). What it answers is not written to again.
type savedReading struct {
	at     time.Time // when it was last found to be as the calls are
	from   savedFrom // zero when the log couldn't say it is unchanged
	out    routingSaving
	groups map[string]groupSaving // by group id
	proofs map[string]*savedProof // the evidence of each

	own  *ownPrices // what its calls are priced by
	sums *savedSum  // its calls before cur
	cur  usage.Cursor
}

// savedLocked is p's reading as of now, with routingSaved held: the last
// one while it is a minute old or made from what one made now would be,
// that one continued when only the log has moved, and one of every call of
// the period otherwise.
func savedLocked(now time.Time, p usage.Period) *savedReading {
	last := routingSaved.out[p]
	if last != nil && now.Sub(last.at) >= 0 && now.Sub(last.at) < savingsKept {
		return last
	}
	// the priciest members as every period and the trace priced them this
	// minute: each period's reading priced every group's members again
	dearest, own := dearOwnNow(now)
	from, known := savedFromNow(now, dearest)
	if last != nil && known && last.from.same(from, now) {
		last.at = now
		return last
	}
	if own.stamp != from.stamp {
		own = &ownPrices{} // a price was set since this minute's were read
	}
	next := &savedReading{at: now, from: from, own: own, sums: newSavedSum()}
	if last != nil && known && last.from.weighs(from, now) {
		// it is as old as the calls it goes on from
		next.from.made = last.from.made
		next.own, next.sums, next.cur = last.own, last.sums, last.cur
	}
	next.read(now, p)
	if !known {
		next.from = savedFrom{}
	}
	if routingSaved.out == nil {
		routingSaved.out = map[usage.Period]*savedReading{}
	}
	routingSaved.out[p] = next
	return next
}

// savedPasses counts the readings of the log for the savings, and
// savedWeighed the calls they went over, for a test.
var savedPasses, savedWeighed atomic.Int64

// read adds the calls logged since r.cur to r.sums and answers them all.
func (r *savedReading) read(now time.Time, p usage.Period) {
	savedPasses.Add(1)
	since := p.Since(now)
	w := &savedWeigh{until: p.Until(now), in: now.Location(), dearest: r.from.dearest, own: r.own, group: groupsOf{}}
	var all *savedSum // r.sums and the calls of the block still filling
	if len(w.dearest) > 0 {
		r.cur = usage.VisitFrom(since, r.cur, func() { r.sums = newSavedSum() },
			func(c usage.Record) { w.add(r.sums, c) },
			func(c usage.Record) {
				if all == nil {
					all = r.sums.clone()
				}
				w.add(all, c)
			})
	}
	if all == nil {
		all = r.sums.clone()
	}
	savedWeighed.Add(w.seen)
	r.groups, r.proofs = all.groups, all.proofs
	r.out = all.saving(since, now, p, w.dearest)
}

// savedWeigh weighs calls against their groups' priciest members.
type savedWeigh struct {
	until   time.Time // none past it are counted, unless it is zero
	in      *time.Location
	dearest map[string]dear
	own     *ownPrices
	group   groupsOf
	seen    int64
}

// savedSum is what calls come to: each group's sum and evidence, each
// day's, and each group's on each day.
type savedSum struct {
	groups map[string]groupSaving
	proofs map[string]*savedProof
	days   map[int]daySaved        // by dateNumber, Day left out
	daily  map[groupDay][2]float64 // cost, alone
	first  int                     // the first of days, 0 for none
}

// groupDay is a group's id and a dateNumber.
type groupDay struct {
	id  string
	day int
}

func newSavedSum() *savedSum {
	return &savedSum{groups: map[string]groupSaving{}, proofs: map[string]*savedProof{},
		days: map[int]daySaved{}, daily: map[groupDay][2]float64{}}
}

// clone is s apart from it: what is answered is sorted and cut to its
// newest calls (savedProof.done), and s goes on adding.
func (s *savedSum) clone() *savedSum {
	c := &savedSum{groups: maps.Clone(s.groups), proofs: make(map[string]*savedProof, len(s.proofs)),
		days: maps.Clone(s.days), daily: maps.Clone(s.daily), first: s.first}
	for id, pr := range s.proofs {
		c.proofs[id] = pr.clone()
	}
	return c
}

// A comparison is the same tokens priced both ways. An empty id means
// the call doesn't qualify. A missing price leaves it out of both sums.
type savedComparison struct {
	id          string
	price       *catalog.Price
	cost, alone float64
	own         bool
}

// compare is shared by the Routing page and the year in review. Neither
// drops a call whose cache made it cost more than the comparison.
func (w *savedWeigh) compare(r usage.Record) savedComparison {
	if r.HandedOn || r.IsRejected() || r.Input+r.Output+r.CacheRead+r.CacheWrite == 0 {
		// a try another took over, one never sent, or one that
		// spent nothing (cancelled, refused): no call to weigh
		return savedComparison{}
	}
	id, ok := w.group.of(r.Requested)
	d, dear := w.dearest[id]
	if !ok || !dear {
		return savedComparison{}
	}
	c := savedComparison{id: id, price: w.own.price(r)}
	if c.price != nil {
		c.cost = r.CostAt(*c.price)
		c.alone, c.own = d.weigh(r, *c.price)
	}
	return c
}

// add counts r in s when it is a call to weigh made before the period's
// end (one stamped ahead of it is not in it, #10031).
func (w *savedWeigh) add(s *savedSum, r usage.Record) {
	w.seen++
	if !w.until.IsZero() && !r.Time.Before(w.until) {
		return
	}
	c := w.compare(r)
	id, p := c.id, c.price
	if id == "" {
		return
	}
	d := w.dearest[id]
	g := s.groups[id]
	g.Member = d.member
	if p == nil {
		g.Unpriced++
		s.groups[id] = g
		s.proofs[id] = s.proofs[id].add(r, nil, 0, 0)
		return
	}
	cost, alone := c.cost, c.alone
	if c.own {
		g.Own++
	}
	lost := d.lost(r, *p, cost, alone)
	g.tally(lost)
	g.Calls++
	g.Cost += cost
	g.Alone += alone
	s.groups[id] = g
	s.proofs[id] = s.proofs[id].add(r, p, cost, alone)
	s.proofs[id].atPeak(r, *p, d)

	day := dateNumber(r.Time.In(w.in))
	ds := s.days[day]
	ds.Cost += cost
	ds.Alone += alone
	ds.Input = ds.Input || lost.MoreInput
	s.days[day] = ds
	gd := s.daily[groupDay{id, day}]
	gd[0] += cost
	gd[1] += alone
	s.daily[groupDay{id, day}] = gd
	if s.first == 0 || day < s.first {
		s.first = day
	}
}

// saving is p's answer, and its groups' evidence done with it: s is not
// added to after it.
func (s *savedSum) saving(since, now time.Time, p usage.Period, dearest map[string]dear) routingSaving {
	out := routingSaving{Period: string(p), Groups: []groupSaved{}, Days: []daySaved{}}
	// in one order, so the totals are the same to the last digit each time
	for _, id := range slices.Sorted(maps.Keys(s.groups)) {
		g := s.groups[id]
		if pr := s.proofs[id]; pr != nil {
			pr.done(id, p, dearest[id], g)
		}
		out.Cost += g.Cost
		out.Alone += g.Alone
		out.Calls += g.Calls
		out.Unpriced += g.Unpriced
		out.tally(g.dearerCalls)
		if g.Calls > 0 {
			out.Groups = append(out.Groups, groupSaved{ID: id, Name: dearest[id].name, groupSaving: g})
		}
	}
	slices.SortFunc(out.Groups, func(a, b groupSaved) int {
		return cmp.Or(cmp.Compare(b.Alone-b.Cost, a.Alone-a.Cost), cmp.Compare(a.ID, b.ID))
	})
	// every day from the period's first (all: the first with a call) to
	// today, so the line is drawn over time, not over the days of calls
	start := s.first
	if !since.IsZero() {
		start = dateNumber(since.In(now.Location()))
	}
	var days []int
	if start != 0 {
		at, today := time.Date(start/10000, time.Month(start/100%100), start%100, 0, 0, 0, 0, now.Location()), dateNumber(now)
		for n := dateNumber(at); n <= today; n = dateNumber(at) {
			d := s.days[n]
			d.Day = at.Format(time.DateOnly)
			out.Days, days = append(out.Days, d), append(days, n)
			at = at.AddDate(0, 0, 1)
		}
	}
	for i := range out.Groups {
		g := &out.Groups[i]
		g.Daily = make([][2]float64, len(days))
		for j, n := range days {
			g.Daily[j] = s.daily[groupDay{g.ID, n}]
		}
	}
	return out
}
