package gateway

import "github.com/yetone/magpie/internal/provider"

// weigh, restingOf and resting are weighAs, candidate.resting and
// candidate.rests by value, as the tests give them what they make on the
// spot.
func weigh(p provider.Provider, cs []candidate, model string, from provider.Protocol) ([]candidate, weighing) {
	return weighAs(&p, cs, model, from, takesTurn)
}

func restingOf(c candidate) (Rest, bool) { return c.resting() }

func resting(c candidate) bool { return c.rests() }

// ptrTo is v where a pointer is wanted: a call's result has no address.
func ptrTo[T any](v T) *T { return &v }
