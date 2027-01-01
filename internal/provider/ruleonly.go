package provider

import (
	"cmp"
	"slices"
	"strings"
)

// A member kept for the group's rules (Group.RuleOnly) takes a request only
// when a rule that matches it names the member. For every other it is out of
// the group, as one a pause rule holds is: a DeepSeek beside a GPT for the
// mechanical work a rule sends it isn't what the rest falls to once GPT's
// accounts are out (Yink88564391 on X, #2101).

// IsRuleOnly is whether the group's member id takes only the requests a rule
// of the group sends it. A Manual group has no rules at work and sends to
// the member picked, so none of its members is.
func (g Group) IsRuleOnly(id string) bool {
	return g.Routing != Manual && g.Routing != Dynamic && slices.Contains(g.RuleOnly, id)
}

// Unruled are the members kept for the group's rules that no rule names:
// nothing is ever sent to them.
func (g Group) Unruled() []string {
	var out []string
	for _, m := range g.Members {
		if g.IsRuleOnly(m) && !g.ruleNames(m) {
			out = append(out, m)
		}
	}
	return out
}

// ruleNames is whether a rule of the group sends requests to its member id.
func (g Group) ruleNames(id string) bool {
	return slices.ContainsFunc(g.Rules, func(r Rule) bool { return !r.Pause && r.Names(id) })
}

// RuleOnly is a model a request's group left out because it is kept for the
// group's rules and none that named it matched.
type RuleOnly struct {
	Member string `json:"member"`          // "provider/model[:effort]"
	Group  string `json:"group,omitempty"` // the group in the group that keeps it; "" the group's own
	Use    string `json:"use"`             // the member kept: the model, or a group in the group
}

// RuleUses says which members the rules that matched a request name in the
// group at way: the member ids from the group routed down to it, none for
// the group itself. ok is false for one whose rules weren't looked at yet;
// one with no rules has none to look at.
type RuleUses func(way []string) (uses []string, ok bool)

// NoRules is the RuleUses of a request no group's rules are looked at for.
func NoRules([]string) ([]string, bool) { return nil, true }

// HasRuleOnly reports whether g, or a group in it on the way to one of ms,
// keeps a member for its rules.
func HasRuleOnly(g Group, ms []Member) bool {
	keeps := func(x Group) bool { return len(x.RuleOnly) > 0 && x.Routing != Manual && x.Routing != Dynamic }
	return keeps(g) || slices.ContainsFunc(ms, func(m Member) bool { return slices.ContainsFunc(m.Via, keeps) })
}

// RuleOnlyOut leaves out of ms the models kept for the rules of g, or of a
// group in it, that uses doesn't name. One of a group whose rules weren't
// looked at yet stays. A model the group has in several places (Member.Also)
// is left out only when every one of them is kept: else it is the first
// place that isn't, in that place's order.
func RuleOnlyOut(g Group, ms []Member, uses RuleUses) (kept []Member, out []RuleOnly) {
	if !HasRuleOnly(g, ms) {
		return ms, nil
	}
	moved := false
	for _, m := range ms {
		by := m.keptForRules(g, uses)
		if by == nil {
			kept = append(kept, m)
			continue
		}
		i := slices.IndexFunc(m.Also, func(o Member) bool { return o.keptForRules(g, uses) == nil })
		if i < 0 {
			out = append(out, *by)
			continue
		}
		o := m.Also[i]
		o.Also = append(append([]Member{m.only()}, m.Also[:i]...), m.Also[i+1:]...)
		o.Amounts = m.Amounts
		kept, moved = append(kept, o), true
	}
	if moved {
		slices.SortStableFunc(kept, func(a, b Member) int { return cmp.Compare(a.At, b.At) })
	}
	return kept, out
}

// GroupsOut leaves out of ms the models reached through a group in the
// group that shut says is closed to the one asking: a group bound to some
// gateway keys (Group.Keys) is theirs as well where another group has it
// (#5827). A model the group has in several places (Member.Also) is left
// out only when every one of them is closed: else it is the first place
// that isn't, in that place's order, and its others are the open ones.
func GroupsOut(ms []Member, shut func(Group) bool) []Member {
	closed := func(m Member) bool { return slices.ContainsFunc(m.Via, shut) }
	if !slices.ContainsFunc(ms, func(m Member) bool { return closed(m) || slices.ContainsFunc(m.Also, closed) }) {
		return ms
	}
	var kept []Member
	moved := false
	for _, m := range ms {
		open := slices.DeleteFunc(slices.Clone(m.Also), closed)
		if !closed(m) {
			m.Also = open
			kept = append(kept, m)
			continue
		}
		if len(open) == 0 {
			continue
		}
		o := open[0]
		o.Also, o.Amounts = open[1:], m.Amounts
		kept, moved = append(kept, o), true
	}
	if moved {
		slices.SortStableFunc(kept, func(a, b Member) int { return cmp.Compare(a.At, b.At) })
	}
	return kept
}

// keptForRules is the group's word that keeps m, at this place of it, for
// rules that didn't name it, looked for from g down; nil when none does.
func (m Member) keptForRules(g Group, uses RuleUses) *RuleOnly {
	named := false // by the model's own id, by a rule of a group it is reached through
	for d := range m.Path {
		by, in := g, ""
		if d > 0 {
			by, in = m.Via[d-1], m.Via[d-1].ID
		}
		us, decided := uses(m.Path[:d])
		decided = decided || !by.Ruled()
		here := slices.ContainsFunc(us, func(u string) bool { return pathNames(m.Path[d:], u) })
		if by.IsRuleOnly(m.Path[d]) && decided && !here && !named {
			return &RuleOnly{Member: m.Spelled(), Group: in, Use: m.Path[d]}
		}
		named = named || slices.ContainsFunc(us, func(u string) bool {
			return !strings.HasPrefix(u, GroupPrefix) && u == m.Path[len(m.Path)-1]
		})
	}
	return nil
}
