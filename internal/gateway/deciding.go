package gateway

// How long a group's classifier keeps its turns waiting: each turn it was
// asked for, the ms from asking it to its answer (or to its last failure),
// kept for the week, so the group's card on the Routing page says what
// routing costs in time beside what it saves in money. A request's own
// wait is in its route (Classified.Ms), which the Usage page's details
// split out of "In magpie"; the usage ledger has no field for it, and a
// new one would rebuild every user's request cache (rowSource).
//
// Kept in the routing history's folder, decidingFile, for the week
// (weekStore): a turn asks its classifier once, and that ask takes far
// longer than the write.

import (
	"math"
	"slices"
	"time"
)

const decidingFile = "deciding.json"

// decidingSample is one turn's wait: when (unix seconds) and how long.
type decidingSample struct {
	At int64 `json:"t"`
	Ms int64 `json:"ms"`
}

var deciding = &weekStore[decidingSample]{file: decidingFile, at: func(s decidingSample) int64 { return s.At }}

// noteDeciding keeps that group's classifier kept a turn waiting ms at now.
func noteDeciding(group string, ms int64, now time.Time) {
	deciding.add(group, decidingSample{At: now.Unix(), Ms: max(ms, 0)}, now)
}

// Deciding is how long a group's classifier kept its turns waiting over
// the last 7 days: how many turns it was asked for, the median and the
// 95th percentile, in ms.
type Deciding struct {
	Turns  int   `json:"turns"`
	Median int64 `json:"median"`
	P95    int64 `json:"p95"`
}

// GroupDeciding is Deciding for group as of now; ok is false for a group
// whose classifier wasn't asked in the week.
func GroupDeciding(group string, now time.Time) (Deciding, bool) {
	var ms []int64
	for _, s := range deciding.week(group, now) {
		ms = append(ms, s.Ms)
	}
	if len(ms) == 0 {
		return Deciding{}, false
	}
	slices.Sort(ms)
	// nearest rank: the value a share of the turns took at most
	at := func(p float64) int64 {
		i := int(math.Ceil(float64(len(ms))*p)) - 1
		return ms[min(max(i, 0), len(ms)-1)]
	}
	return Deciding{Turns: len(ms), Median: at(0.5), P95: at(0.95)}, true
}
