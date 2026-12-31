package gateway

import (
	"math"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// Dynamic weighs how fast each model answered lately. One it never asked
// has no speed, and one that was slow once would keep that for good, so
// a model as good as the one picked, and maybe faster, would never be
// found out. Two things keep that from happening: a speed counts for less
// the older it is (speedGuess), and now and then a turn goes to a model
// whose speed isn't known (dynamicProbe), as Speed first does
// (routes.Fastest).

const (
	// speedUnknown is what a speed not known is weighed at.
	speedUnknown = 0.60
	// speedFades: past speedStale, what was measured counts half as much
	// after each of these.
	speedFades = 24 * time.Hour

	// probeSure: a speed that counts less than this is worth measuring
	// again: about a day after the last answer.
	probeSure = 0.50
	// probeShort is how much less suited to the turn than the one picked a
	// model being timed may be.
	probeShort = 0.10
	// probeAgain: a model tried isn't tried again for this long, whatever
	// came of it: an answer may tell no speed.
	probeAgain = time.Hour
	// probeBytes: a larger request isn't used to time a model. The turn
	// after may go elsewhere, and such a conversation is dear to read anew.
	probeBytes = 256 << 10
)

// speedGuess is how fast c is likely to answer, from 0 to 1: what was
// measured, as far as it still counts, and speedUnknown for the rest. best
// is the same with the rest as fast as can be, and sure how far the time to
// the first token still counts, from 0 to 1.
func speedGuess(c *candidate, now time.Time) (score, best, sure float64) {
	r, _ := speeds.get(c.restID())
	counts := func(v float64, at time.Time) float64 {
		if v <= 0 || at.IsZero() {
			return 0
		}
		if old := now.Sub(at) - speedStale; old > 0 {
			return math.Exp2(-old.Hours() / speedFades.Hours())
		}
		return 1
	}
	first, firstSure := clamp01(1-math.Log(math.Max(r.TTFT, 500)/500)/math.Log(15000.0/500)), counts(r.TTFT, r.At)
	pace, paceSure := clamp01(r.TPS/100), counts(r.TPS, r.TPSAt)
	with := func(unknown float64) float64 {
		return 0.70*(firstSure*first+(1-firstSure)*unknown) + 0.30*(paceSure*pace+(1-paceSure)*unknown)
	}
	return with(speedUnknown), with(1), firstSure
}

var dynProbes = struct {
	sync.Mutex
	n     map[string]int       // group id → turns that could have timed a model, since one did
	tried map[string]time.Time // unit key → when it was last given a turn for it
}{n: map[string]int{}, tried: map[string]time.Time{}}

func forgetDynamicProbes() {
	dynProbes.Lock()
	dynProbes.n, dynProbes.tried = map[string]int{}, map[string]time.Time{}
	dynProbes.Unlock()
}

// dynamicProbe is where in the ranking the model is that takes this turn to
// have its speed measured, 0 for none. Only one that suits the turn about as
// well as the first, and would be picked over it if it were as fast as can
// be, is worth a turn; of those the likeliest gets it, one turn in
// routes.ProbeEvery. weight is what speed counts for in the ranking.
func dynamicProbe(groupID string, units []dynamicUnit, orderIdx []int, scored []DynamicCandidate, weight float64, floor string, now time.Time) int {
	dynProbes.Lock()
	defer dynProbes.Unlock()
	at, most := 0, scored[0].Total
	for k := 1; k < len(orderIdx); k++ {
		u, sc := &units[orderIdx[k]], scored[k]
		switch {
		case !u.awake, sc.Health < 0.40, sc.Quality < scored[0].Quality-probeShort,
			u.hasAllow && u.usedPct >= routes.UsedShare,
			floor != "" && provider.TierRank(u.profile.Tier) < provider.TierRank(floor):
			continue
		}
		if last, ok := dynProbes.tried[u.key]; ok && now.Sub(last) < probeAgain {
			continue
		}
		score, best, sure := speedGuess(&u.head, now)
		if might := sc.Total + weight*(best-score); sure < probeSure && might > most {
			at, most = k, might
		}
	}
	if at == 0 {
		return 0
	}
	if dynProbes.n[groupID]++; dynProbes.n[groupID] < routes.ProbeEvery {
		return 0
	}
	dynProbes.n[groupID] = 0
	for k, last := range dynProbes.tried {
		if now.Sub(last) >= probeAgain {
			delete(dynProbes.tried, k)
		}
	}
	dynProbes.tried[units[orderIdx[at]].key] = now
	return at
}
