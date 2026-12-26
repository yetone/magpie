package gateway

// Weighted routing (#841): a provider's requests spread over its keys by
// each key's weight, and a subscription's over its accounts by each
// account's (provider.AccountWeights, rubbzha on X), as NGINX's smooth
// weighted round robin does — keys
// weighing 3 and 1 go a, a, b, a, a, a, b, a…, the ratio held over a
// handful of requests rather than only on average. A key resting after a
// failure is left out of the round while it rests, so the others share
// its requests by their own weights and it takes up its share when it is
// back. A conversation still stays with the key that answered it while
// its affinity says (affinity.go); a request kept so counts against the
// key that took it, not the one the round picked (weightedKept), so new
// conversations make up the share.
//
// A group routed by weight (#1910) spreads its requests over its members
// the same way, by each member's weight (provider.Group.Weights): a
// member's own keys are ordered by its provider's routing, and a group in
// it is one member, planned by its own.

import (
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// keyWeight is a candidate's weight: its account's (provider.AccountWeights,
// rubbzha on X) or its key's, 1 when none.
func keyWeight(c *candidate) float64 {
	if c.p.Account != nil {
		return c.p.AccountWeight(c.p.Account.User)
	}
	return c.p.FirstKeyWeight()
}

// spentRest says whether c rests out of its quota or its credit, not for
// a rate limit or a failure: routes.Seat.Spent, what Drain goes on from.
func spentRest(c *candidate) bool {
	r, ok := c.resting()
	return ok && (r.Why == failQuota || r.Why == failCredit)
}

// rests says whether c rests now, or its account is signed out, as
// restLast will find: either way it takes no turn.
func (c *candidate) rests() bool {
	if signedOutNow(c) {
		return true
	}
	if _, ok := restOf(c.restKey()); ok {
		return true
	}
	if c.restID() != c.restKey() {
		_, ok := restOf(c.restID())
		return ok
	}
	return false
}

// weightedKept moves the pick of picked's round to kept, when affinity
// keeps a conversation with kept, another key of the same weighted
// provider, or another member of a group routed by weight that both are
// in: the round counts the requests each key, and each member, really
// took.
func weightedKept(picked, kept *candidate) {
	if routingOf(picked.p.Routing) == provider.Weighted && picked.p.ID == kept.p.ID && picked.rest != kept.rest {
		routes.MoveRound(picked.p.ID, picked.rest, kept.rest)
	}
	for _, s := range picked.seats {
		for _, t := range kept.seats {
			if s.round == t.round && s.member != t.member {
				routes.MoveRound(s.round, s.member, t.member)
			}
		}
	}
}

// weightSlack is how many requests further over its share by weight a
// key, account or member may run than the one its round picks now, for
// a conversation kept on it by its cache, before the conversation's next
// turn goes to that pick (weightedAhead, affine's "share"). A kept
// conversation's requests are charged where they went (weightedKept),
// and new conversations make the share up; with fewer conversations
// going than accounts nothing makes it up, and one cached conversation
// took every request of a pool weighted alike while the others sat idle
// (gaubeebangeel on X). A move sends the conversation's prompt once
// uncached to the new one, so it waits for the share to be this far out,
// and for a new turn: within a turn's tool rounds, where most of an
// agent's requests and cache reads are, it stays. One conversation moves
// about once in weightSlack requests, whatever the number of accounts;
// conversations that keep the share between them keep their caches.
const weightSlack = 20

// weightedAhead says whether kept, which answered a conversation, has
// run more than weightSlack requests further over its share than picked,
// the pick of the round of their provider routed by weight, or of a
// group routed by weight both are members of.
func weightedAhead(picked, kept *candidate) bool {
	if routingOf(picked.p.Routing) == provider.Weighted && picked.p.ID == kept.p.ID && picked.rest != kept.rest &&
		routes.Ahead(picked.p.ID, kept.rest)-routes.Ahead(picked.p.ID, picked.rest) > weightSlack {
		return true
	}
	for _, s := range picked.seats {
		for _, t := range kept.seats {
			if s.round == t.round && s.member != t.member && routes.Ahead(s.round, t.member)-routes.Ahead(s.round, s.member) > weightSlack {
				return true
			}
		}
	}
	return false
}

// wrrSeat is a candidate's place in the round of a group routed by
// weight it is in: the round (the group's ref) and the member it is of.
type wrrSeat struct{ round, member string }

// weightedUnits orders the units of a group g routed by weight — each
// member, a group in it as one — by g's round over their members'
// weights: the one it picks first, the others after it in their order,
// for failover. heads are what each is weighed by: one resting is left
// out of the round. dry, the round is read and left as it was
// (routes.Peek).
func weightedUnits(g provider.Group, members []string, heads []candidate, dry bool) []int {
	weights, rests := make([]int, len(members)), make([]bool, len(members))
	for i, m := range members {
		weights[i], rests[i] = provider.WeightTenths(g.MemberWeight(m)), heads[i].rests()
	}
	pool := provider.GroupPrefix + g.ID
	if dry {
		pool = routes.Peek(pool)
	}
	return routes.First(routes.Round(pool, members, weights, rests), len(members))
}
