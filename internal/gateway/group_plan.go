package gateway

import (
	"cmp"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
)

// GroupPlan is where a group's requests would go now, as its editor shows
// it under the routing picked (humorce on Discord): the gateway's own
// plan of the group (planGroup) over the state it has now, made dry — no
// request sent, nothing recorded, no pool's turn, round, probe or
// Until used up moved (routes.Peek).
type GroupPlan struct {
	Routing string `json:"routing"`
	// Depends says what decides the order besides what is shown: "fit",
	// the request's length (Small context first takes the smallest window
	// that holds it); "manual", the member the user picked takes every
	// request; "plugin", the plugin whose routing it is orders each
	// request, and isn't asked for a preview — the rows are in their
	// listed order.
	Depends string `json:"depends,omitempty"`
	// Media: no chat goes to the group, whose members make images or
	// videos or serve speech, transcriptions, embeddings or rerank. Its
	// rows are weighed as such a request is (candidate.media).
	Media bool `json:"media,omitempty"`
	// Rows are the keys and accounts in the order a request would try
	// them, the first first; Out those it leaves out now (paused, at a
	// cap, without the model).
	Rows []PlanRow `json:"rows"`
	Out  []PlanRow `json:"out,omitempty"`
}

// PlanRow is one key or account of a GroupPlan, with what the gateway
// weighed it by (Weighed) and the group's member it is of, as the group
// spells it.
type PlanRow struct {
	Weighed
	Member string `json:"member"`
	// Share is, in a group routed by weight, the part of its requests
	// the member takes while those awake share them (Group.Weights).
	Share float64 `json:"share,omitempty"`
	// Paused: a pause rule holds the member now.
	Paused bool `json:"paused,omitempty"`
	// RuleOnly: the member takes only what a rule sends it.
	RuleOnly bool `json:"ruleOnly,omitempty"`
	// After: how much of that rule's amount is gone and when the member
	// is back, when it has one (provider.PauseAfter).
	After *provider.PausedAfter `json:"after,omitempty"`
}

// planFrom is the API a preview plans a request for: keys made for one
// API are weighed for it as System One's are.
const planFrom = provider.Chat

// PlanGroup is g's GroupPlan, for a draft not saved yet as well: its
// members found now (provider.MembersOf), the pauses that hold for a
// request with no agent or folder named, the manual group's rules
// waiting as the gateway's do (Group.Live).
func PlanGroup(g provider.Group) GroupPlan {
	return planGroupOf(g, func(ms []provider.Member) []provider.Member { return ms })
}

// planGroupOf is PlanGroup of the members less leaves of g's: those a
// gateway key may be served by (keyMembers).
func planGroupOf(g provider.Group, less func([]provider.Member) []provider.Member) GroupPlan {
	g = g.Live()
	out := GroupPlan{Routing: g.Routing, Rows: []PlanRow{}}
	switch {
	case g.Routing == provider.SmallFirst:
		out.Depends = "fit"
	case g.Routing == provider.Manual:
		out.Depends = "manual"
	case g.Routing == provider.Dynamic:
		out.Depends = "dynamic"
	case g.Routing != "" && routes.Served(g.Routing) && !builtinRouting(g.Routing):
		out.Depends = "plugin"
	}
	all := provider.MembersOf(g)
	ms := less(all)
	pl := planned{dry: true, decides: g.Decides()}
	if len(all) == 0 {
		// no chat goes to it: where a request for what its members make
		// or serve would go
		ms = less(provider.NoChatMembersOf(g))
		out.Media = len(ms) > 0
		pl.media = out.Media
	}
	open, paused := provider.PausedOut(g, ms, "", "", time.Now(), amountUsed)
	live, _ := provider.RuleOnlyOut(g, open, provider.NoRules)
	// the member a row is of: the one reached through the row's own
	// groups first, as two groups in the group may each have the model
	// on accounts of their own (abcd___1 on Discord), else the first
	memberOf := func(w Weighed) string {
		first := ""
		for _, m := range ms {
			if m.Provider.ID == w.Provider && m.Model == w.Model && len(m.Path) > 0 {
				if slices.Equal(m.Groups(), w.Via) {
					return m.Path[0]
				}
				if first == "" {
					first = m.Path[0]
				}
			}
		}
		return first
	}
	if len(live) > 0 {
		cs, pl := planGroupFor(g, live, planFrom, pl)
		for i, c := range cs {
			if i >= len(pl.order) {
				break
			}
			out.Rows = append(out.Rows, PlanRow{Weighed: pl.order[i], Member: cmp.Or(c.member, memberOf(pl.order[i]))})
		}
		for _, w := range pl.left {
			if w.Held {
				continue // held to the accounts the group names: the user's own choice
			}
			out.Out = append(out.Out, PlanRow{Weighed: w, Member: memberOf(w)})
		}
	}
	among := func(ms []provider.Member, m provider.Member) bool {
		return slices.ContainsFunc(ms, func(l provider.Member) bool {
			return l.Provider.ID == m.Provider.ID && l.Model == m.Model && slices.Equal(l.Path, m.Path)
		})
	}
	for _, m := range ms {
		if len(m.Path) == 0 || among(live, m) {
			continue
		}
		row := PlanRow{Weighed: Weighed{Provider: m.Provider.ID, Name: m.Provider.Name, Icon: m.Provider.Icon, Model: m.Model, Kind: "provider"}, Member: m.Path[0], Paused: !among(open, m), RuleOnly: among(open, m)}
		if i := slices.IndexFunc(paused, func(p provider.Paused) bool { return p.Member == m.Spelled() }); i >= 0 {
			row.After = paused[i].After
		}
		out.Out = append(out.Out, row)
	}
	if routingOf(g.Routing) == provider.Weighted {
		shareOut(g, out.Rows)
	}
	return out
}

// shareOut sets each row's Share: its member's weight over those of the
// members with a row awake, as the group's round shares requests among
// those not resting nor signed out.
func shareOut(g provider.Group, rows []PlanRow) {
	seen, total := map[string]bool{}, 0.0
	for _, r := range rows {
		if r.fresh() && !r.SignedOut && !seen[r.Member] {
			seen[r.Member] = true
			total += g.MemberWeight(r.Member)
		}
	}
	if total == 0 {
		return
	}
	for i := range rows {
		if seen[rows[i].Member] {
			rows[i].Share = g.MemberWeight(rows[i].Member) / total
		}
	}
}

// builtinStrategy is routing's strategy when it is one of magpie's own
// (Smart, or routes.Builtin), whose state a preview reads by routes.Peek
// and leaves as it was. A plugin's own may keep state of its own, so a
// preview doesn't run it (ok false): its pool is left in its order.
func builtinStrategy(routing string) (routes.Strategy, bool) {
	if routing == "" {
		return routes.Smart, true
	}
	st, ok := routes.Builtin[routing]
	return st, ok
}

func builtinRouting(routing string) bool {
	_, ok := builtinStrategy(routing)
	return ok
}
