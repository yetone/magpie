package gateway

import (
	"slices"
	"time"
)

// samePlanAside takes out of left, a provider's accounts whose own list lacks
// model, those on the ChatGPT plan of one that lists it
// (provider.ListedAlike), and puts them behind aside: tried after the
// accounts that list the model, when those are at their limit or fail
// another way, and before the provider's fallbacks. Left out as the others are,
// such an account was asked only once one that lists the model had refused
// it (unlistedNext), so with that one at its limit its own allowance went
// unused, "its plan doesn't include the model" (Kautism on Discord). One
// that turned the model down lately (noteLacks) stays left out. barred
// counts for the plan too: an account held at its cap still says what the
// plan has. n is Provider.AtOnce: where that many are kept already, such an
// account is a reserve as those past them are (keepAtOnce).
func samePlanAside(n int, model string, out, aside, left, barred []candidate) (asides, rest []candidate) {
	kept, now := len(out)+len(aside), time.Now()
	for i := range left {
		c := &left[i]
		on := func(l []candidate) bool {
			return slices.ContainsFunc(l, func(o candidate) bool { return c.p.ListedAlike(&o.p, model) })
		}
		if lacksModel(c, now) || !on(out) && !on(aside) && !on(barred) {
			rest = append(rest, left[i:i+1]...)
			continue
		}
		c.samePlan = true
		if n > 0 && kept >= n {
			c.reserve = n
		}
		kept++
		aside = append(aside, left[i:i+1]...)
	}
	return aside, rest
}

// samePlanOut splits the accounts samePlanAside put among cs from the rest.
func samePlanOut(cs []candidate) (others, alike []candidate) {
	for i := range cs {
		if cs[i].samePlan {
			alike = append(alike, cs[i:i+1]...)
		} else {
			others = append(others, cs[i:i+1]...)
		}
	}
	return others, alike
}

// samePlanTurned is whether c, asked though its own list lacks the model
// (samePlanAside), turned it down as one it doesn't serve: not a cause to
// tell the agent of, as what the accounts that list it failed with is.
func samePlanTurned(c *candidate, hw *holdWriter) bool {
	return c.samePlan && hw.failed() && unservedTry(c, hw.code(), hw.errBody())
}
