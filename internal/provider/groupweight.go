package provider

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// MemberWeight is the share of the group's requests its member id takes
// when the group routes by weight (Group.Weights): 1 when none is set.
func (g Group) MemberWeight(id string) float64 {
	return joinWeight(g.Weights[id], g.WeightTenths[id])
}

// SetMemberWeight sets the share the group's member id takes when the
// group routes by weight; 1, or 0, is the default, left out.
func (g *Group) SetMemberWeight(id string, weight float64) {
	ws := joinWeights(g.Weights, g.WeightTenths)
	if ws == nil {
		ws = map[string]float64{}
	}
	if ws[id] = weight; weight <= 0 {
		delete(ws, id)
	}
	g.Weights, g.WeightTenths = splitWeights(ws)
}

// renameWeights spells each member the group weighs as to spells it now,
// those it gives "" dropped, and so when each was last put behind
// another (BehindAt).
func (g *Group) renameWeights(to func(string) string) {
	behind := g.BehindAt
	g.BehindAt = nil
	for m, at := range behind {
		if m = to(m); m == "" || !at.After(g.BehindAt[m]) {
			continue
		}
		if g.BehindAt == nil {
			g.BehindAt = map[string]time.Time{}
		}
		g.BehindAt[m] = at
	}
	g.Weights, g.WeightTenths = splitWeights(renamedWeights(joinWeights(g.Weights, g.WeightTenths), to))
}

// renamedWeights is weights with each member as to spells it now, those
// it gives "" dropped; nil when none is left.
func renamedWeights[V int | float64](weights map[string]V, to func(string) string) map[string]V {
	var out map[string]V
	for m, w := range weights {
		if m = to(m); m == "" {
			continue
		}
		if out == nil {
			out = map[string]V{}
		}
		out[m] = max(out[m], w)
	}
	return out
}

// cleanWeights keeps g's weights to its members as Members spells them,
// each weighing MinWeight to MaxKeyWeight, as a provider's keys do (#841):
// 1, the default, and 0 are left out, and one outside the range is
// refused.
func cleanWeights(entries []Entry, g *Group) error {
	for m, w := range g.Weights {
		if w < 0 || w > MaxKeyWeight {
			id, _ := memberFastIn(entries, strings.TrimSpace(m))
			return fmt.Errorf("%s weighs %d: a member's weight is %v to %d", cleanMember(entries, id), w, MinWeight, MaxKeyWeight)
		}
	}
	g.renameWeights(func(m string) string {
		id, _ := memberFastIn(entries, strings.TrimSpace(m))
		if id = cleanMember(entries, id); slices.Contains(g.Members, id) {
			return id
		}
		return ""
	})
	return nil
}
