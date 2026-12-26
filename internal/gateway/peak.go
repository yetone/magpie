package gateway

// A plan's peak hours (kaising00 on X: "When peak hour pricing, can it
// choose another provider first in a routing group of the same model?
// E.g. Z.ai coding plan has 3x pricing 2–6pm weekdays"). In a routing
// group, a key or account whose plan counts a call against its
// allowance at a higher rate in the hours it is made in
// (provider.PlanPeakUntil: the GLM Coding Plan's 14:00 to 18:00 UTC+8 on
// weekdays) is tried after the group's members that serve the same model
// on another plan and aren't in such hours, for as long as the hours
// last; outside them it is back in the place the group's routing gives
// it. Nothing is set for it: magpie knows the plan's hours.
//
// It goes behind a plan alone: a subscription's account, a key on a plan
// (provider.BillingKind), or a key whose plan windows magpie reads. A
// pay-as-you-go key, or one magpie can't tell, keeps its place behind
// it: a call there spends money the plan's allowance already covers.
// One used up with nothing to go on with is no place to go first
// either. It passes only those right after it, each of the same model
// (provider.AutoGroupOf: the model as vendors agree on it, or as the
// user said it is the same as another) and an off-peak plan or in peak
// hours too, and stops at any other: it never hands a request to another
// model the user put after it, nor puts a key that spends money ahead of
// it.
//
// It orders the group as sinking does, before it (a key rate limited
// with quota left still goes to the very back), and where sinking does:
// not in a group routed In turn or by weight, whose order goes round
// already, nor a manual one. A conversation whose prompt the member has
// cached stays on it all the same (affinity's "cache"), as it does
// whatever else reorders the group: going elsewhere would send the
// whole prompt again, uncached, which costs the other plan more than the
// cache read saves this one. Only a new conversation, or one whose cache
// went cold, goes to the one ahead.

import (
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// peakClock is the time peak hours are read at; a test holds it.
var peakClock = time.Now

// planPeakOf is provider.Provider.PlanPeakUntil; a test that can't send
// to the plans' own hosts says which are in peak hours itself.
var planPeakOf = (*provider.Provider).PlanPeakUntil

// peaks says whether an order routed so puts a plan in its peak hours
// behind: as sinks, every routing but those that go round and Manual.
func peaks(routing string) bool {
	return !goesRound(routing) && routing != provider.Manual
}

// offPeakPlan says whether c, not in peak hours itself, is a plan a
// member in its peak hours goes behind: an account, or a key on a plan,
// that has something left.
func offPeakPlan(c *candidate, now time.Time) bool {
	switch c.p.BillingKind() {
	case provider.BillingPlan:
	case "":
		// one magpie can't tell by its provider (MiniMax's, Ollama
		// Cloud's, Synthetic's), which tells its plan's windows
		if a, ok := c.allowance(); !ok || len(a) == 0 {
			return false
		}
	default:
		return false
	}
	return c.full(now).IsZero()
}

// peakBehind is out, the candidates of a group depth groups down from the
// one asked for, as planned, with each one in its plan's peak hours moved
// past those right after it of the same model on another plan that
// isn't, and order, what the trace says of each, kept with them: the one
// moved says till when (Weighed.PlanPeak). The others keep their order.
// A group in the group is planned by its own routing, whatever this
// one's (#576), so it is one place here: a member of it is moved, or
// moved behind, only within it (sinkOwn), and one of this group's that
// goes behind one of its members goes behind the whole of it.
func peakBehind(out []candidate, order []Weighed, now time.Time, depth int) ([]candidate, []Weighed) {
	if len(out) < 2 || len(order) < len(out) {
		return out, order
	}
	// unit is the group in the group order[i] is of, "" for one of this
	// group's own
	unit := func(i int) string {
		if len(order[i].Via) > depth {
			return order[i].Via[depth]
		}
		return ""
	}
	// until[i]: when out[i]'s peak hours end, zero for none; inPeak: one
	// of this group's own is in them
	until := make([]time.Time, len(out))
	inPeak := false
	for i := range out {
		c := &out[i]
		until[i] = planPeakOf(&c.p, c.model, now)
		inPeak = inPeak || !until[i].IsZero() && unit(i) == ""
	}
	if !inPeak {
		return out, order
	}
	same := make([]string, len(out))
	for i, c := range out {
		same[i] = provider.AutoGroupOf(c.p.ID, c.model)
	}
	// ahead[j]: whether out[j] is an off-peak plan, asked once each
	ahead := map[int]bool{}
	offPeak := func(j int) bool {
		ok, had := ahead[j]
		if !had {
			ok = until[j].IsZero() && offPeakPlan(&out[j], now)
			ahead[j] = ok
		}
		return ok
	}
	// behind[j]: those in peak hours that go right after j
	behind := map[int][]int{}
	moved := make([]bool, len(out))
	for i := range out {
		if until[i].IsZero() || unit(i) != "" {
			continue
		}
		// it passes those right after it of its model, each in peak hours
		// too or an off-peak plan, a group in the group whole, and goes
		// behind the last off-peak plan of them: never past one of
		// another model, nor one that spends money or that magpie can't
		// tell
		to := -1
		for j := i + 1; j < len(out); {
			e := j
			if u := unit(j); u != "" {
				for e+1 < len(out) && unit(e+1) == u {
					e++
				}
			}
			passes, plan := true, false
			for k := j; k <= e; k++ {
				switch {
				case same[k] != same[i]:
					passes = false
				case offPeak(k):
					plan = true
				case until[k].IsZero():
					passes = false
				}
			}
			if !passes {
				break
			}
			if plan {
				to = e
			}
			j = e + 1
		}
		if to < 0 {
			continue
		}
		behind[to] = append(behind[to], i)
		moved[i] = true
	}
	if len(behind) == 0 {
		return out, order
	}
	cs, ws := make([]candidate, 0, len(out)), make([]Weighed, 0, len(order))
	for j := range out {
		if moved[j] {
			continue
		}
		cs, ws = append(cs, out[j]), append(ws, order[j])
		for _, i := range behind[j] {
			w := order[i]
			u := until[i]
			w.PlanPeak = &u
			cs, ws = append(cs, out[i]), append(ws, w)
		}
	}
	return cs, append(ws, order[len(out):]...)
}
