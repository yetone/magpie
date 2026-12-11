package provider

import (
	"sort"
	"time"
)

// Spend is a call's cost on a key: when it was made, and what it cost in
// USD.
type Spend struct {
	At  time.Time
	USD float64
}

// KeySpends is usage.KeySpends, which package usage sets: each call on
// the key keyID from start on that cost something, from this computer
// and the others synced here, oldest first; ok false as KeySpentShared's.
// nil (a test of this package alone) draws a typed balance no curve.
var KeySpends func(keyID string, start time.Time) ([]Spend, bool)

// ownTrendStep is how far apart a typed balance's curve has its points.
const ownTrendStep = time.Hour

// ownBalanceTrend is the curve of a balance typed by hand (TonyRL on
// Discord): what was typed less what magpie counted spent on the key by
// each hour, as the card counts what is left now, nil while that can't be
// counted. It is drawn from the last refill on and, with no credit that
// expires, from each refill before it as far as the curve shows, back to
// when it was typed; with such credit, from when the last of it began or
// ended, as what was left before can't be told from the spend alone.
// Nothing of it is kept: the spend is in the usage ledger.
func ownBalanceTrend(b OwnBalance, e BalanceEstimate, keyID string, now time.Time) *BalanceTrend {
	if KeySpends == nil || e.Left == nil || e.SpentUnknown {
		return nil
	}
	start := e.From
	for _, x := range b.Expiring {
		if x.At.After(start) && !x.At.After(now) {
			start = x.At
		}
		if end, ok := x.End(now.Location()); ok && end.After(start) && !end.After(now) {
			start = end
		}
	}
	if e.Expired != nil && e.Expired.After(start) {
		start = *e.Expired
	}
	// the starts of the cycles drawn, the last first: before it, the
	// refills since the balance was typed that the curve reaches
	shown := now.Add(-balanceShowSpan)
	cycles := []time.Time{start}
	if len(b.Expiring) == 0 && e.Refill != nil {
		for c := start; c.After(b.At) && c.After(shown); {
			c = e.Refill.Last(c.Add(-time.Nanosecond))
			if c.Before(b.At) {
				c = b.At
			}
			cycles = append(cycles, c)
		}
	}
	spends, ok := KeySpends(keyID, cycles[len(cycles)-1])
	if !ok {
		return nil
	}
	// what was spent before t, in USD, from the first cycle's start
	sum := make([]float64, len(spends)+1)
	for i, s := range spends {
		sum[i+1] = sum[i] + s.USD
	}
	before := func(t time.Time) float64 {
		return sum[sort.Search(len(spends), func(i int) bool { return !spends[i].At.Before(t) })]
	}
	rate := 1.0
	if e.Currency == "cny" {
		rate = e.Rate
		if rate <= 0 && sum[len(spends)] != 0 {
			return nil // spend counted at no rate: unknown
		}
	}
	var pts []BalancePoint
	add := func(at time.Time, v float64) {
		// a flat stretch keeps its ends alone
		if n := len(pts); n >= 2 && pts[n-1].Amount == v && pts[n-2].Amount == v {
			pts[n-1].At = at
			return
		}
		pts = append(pts, BalancePoint{At: at, Amount: v})
	}
	for i := len(cycles) - 1; i >= 0; i-- {
		from := cycles[i]
		end := now
		if i > 0 {
			end = cycles[i-1]
		}
		if !end.After(shown.Add(-ownTrendStep)) || !end.After(from) {
			continue
		}
		// a cycle before the last starts whole, the last from what is
		// left now and what was spent since each point
		at := func(t time.Time) float64 {
			if i > 0 {
				return round4(e.Set - (before(t)-before(from))*rate)
			}
			return round4(*e.Left + (before(now)-before(t))*rate)
		}
		for t := from; t.Before(end); t = t.Add(ownTrendStep) {
			if !t.Before(shown) {
				add(t, at(t))
			}
		}
		// what was left at the refill, a moment before it
		if last := end.Add(-time.Second); i > 0 && (len(pts) == 0 || last.After(pts[len(pts)-1].At)) {
			add(last, at(end))
		}
	}
	add(now, round4(*e.Left))
	tr := balanceTrend(pts, now)
	// a balance that refills before the pace runs it out doesn't run out
	if tr != nil && tr.RunsOut != nil && e.Next != nil && tr.RunsOut.After(*e.Next) {
		tr.RunsOut = nil
	}
	return tr
}
