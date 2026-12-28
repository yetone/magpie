package budget

import "github.com/yetone/magpie/internal/usage"

// tokensMost is the most tokens of a kind one call is believed to have
// used: past any call there is, and far enough under what an int64 holds
// that no sum of calls runs over and comes out below nothing.
const tokensMost = 1_000_000_000_000

// believed is rec with the token counts its provider gave held to what a
// call can have used: none below 0 and none past tokensMost. A key's
// limits, a provider's budgets and a group's pauses are sums of these
// rows, so a reply that counted -1,000,000 tokens gave its caller back a
// million of the limit, on calls to every other provider too.
func believed(rec usage.Record) usage.Record {
	for _, n := range []*int{&rec.Input, &rec.Output, &rec.CacheRead, &rec.CacheWrite, &rec.CacheWrite1h, &rec.Reasoning} {
		*n = min(max(*n, 0), tokensMost)
	}
	// a part of the cache write, priced apart from the rest of it
	rec.CacheWrite1h = min(rec.CacheWrite1h, rec.CacheWrite)
	return rec
}
