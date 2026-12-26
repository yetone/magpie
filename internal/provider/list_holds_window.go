package provider

// A window the user set for all of a provider's models ("*", Contexts) is
// no larger than the window the provider's own fetched list gives a
// model (windowIn, #2112). That list is the vendor's word only as of when
// it was fetched, and a provider of the user's own was fetched only when
// asked (autolist.go; every KeptListEvery since): qzcn2 on X set their relay to 393216 for all its
// models once its server took 393216, while its list, fetched when the
// server still said 262144, held every model, and so OpenCode's
// limit.context and every agent's window, at 262144 until the list was
// fetched again by hand.
//
//   - A list that holds the window the user set (ListHoldsWindow) is
//     fetched again by the gateway every HeldListEvery unless the user set
//     a RefreshEvery, so a window the vendor raises later reaches the
//     agents by itself.
//   - Once the provider was edited after its list was fetched, a held list
//     is due at once (heldSinceEdit): the window was set over a list that
//     may be older than it, from the window's editor, the CLI or another
//     computer's sync alike. The editor's save also fetches it straight
//     away, so the page and the agents have it on that save.
//
// A list fetched again that still gives the smaller window keeps holding
// the user's: that is the vendor's word now, as #2112 has it. A window set
// for the model itself is never held, so it never makes a list due.

import (
	"slices"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// HeldListEvery is how often, as RefreshEvery writes it, the gateway
// fetches the list of a provider that holds the window its user set for
// all its models (ListHoldsWindow), when the user set no RefreshEvery.
// "off" (magpie provider refresh-every <id> off) asks it only when told,
// as before.
const HeldListEvery = "6h"

// ListHoldsWindow says the window the user set for all of p's models
// ("*") is held, for one of the models p serves, below what they set by
// the window p's own fetched list gives that model: a list fetched before
// its vendor raised the window holds it down until it is fetched again.
// Only a provider of the user's own keeps such a list (ownList).
func (p *Provider) ListHoldsWindow() bool {
	n := p.Contexts["*"]
	if n <= 0 || !p.ownList() || !p.lists() {
		return false
	}
	live, _, ok := p.live()
	if !ok {
		return false
	}
	// by the ids the user lists them by (SetModelID), as Contexts and the
	// picks name them
	listed := p.ids().list(live)
	picked := p.Models
	if len(p.Match) > 0 {
		picked = append(slices.Clone(picked), p.MatchedOf(listed, picked)...)
	}
	for _, m := range listed {
		// one set for the model is its own, never held; a model not
		// picked isn't served, and holds nothing an agent is told
		if p.Contexts[m.ID] > 0 || p.picking() && !slices.Contains(picked, m.ID) {
			continue
		}
		if most := max(catalog.Window(m.Context), m.MaxContext); most > 0 && most < n {
			return true
		}
	}
	return false
}

// heldSinceEdit says p's list, fetched at, holds the window its user set
// for all its models and was fetched before p was last edited: the window
// may have been set over a list older than it, so the list is due now,
// whatever its schedule says. A fetch that answers clears it; one that
// fails waits listRetry as any other.
func heldSinceEdit(p Provider, at time.Time) bool {
	return !p.Edited.IsZero() && at.Before(p.Edited) && p.ListHoldsWindow()
}
