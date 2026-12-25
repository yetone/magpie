package gateway

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// NamedLevels is r with its reasoning levels by the names the user knows
// them by: Codex's Persistent for the Responses API's word for it,
// "disabled" (persistentOn), which read as reasoning switched off
// (MiPoNianYou on X; usage.AskedLevel is the ledger's). The trace and its
// history keep the words as they were said, so a route kept before this is
// named too.
//
// Which word a "disabled" is, the request says: it was asked on Responses
// (Persistent), whatever app ran Codex. A route kept before that was noted
// is known by its agent, Codex asking on Responses alone, or by a level
// that has the name already, which only a request for Persistent is asked
// or sent at. A Chat client's own "disabled" has none of these, and stays.
func (r Route) NamedLevels() Route {
	const name = provider.PersistentEffort
	if !r.Persistent && r.Agent != "codex" && r.Effort != name && !slices.ContainsFunc(r.Tries, func(t Try) bool { return t.Effort == name }) {
		return r
	}
	wire := func(e string) bool { return strings.EqualFold(e, "disabled") }
	if wire(r.Effort) {
		r.Effort = name
	}
	if slices.ContainsFunc(r.Tries, func(t Try) bool { return wire(t.Effort) }) {
		r.Tries = slices.Clone(r.Tries) // the trace's own is not written
		for i := range r.Tries {
			if wire(r.Tries[i].Effort) {
				r.Tries[i].Effort = name
			}
		}
	}
	return r
}
