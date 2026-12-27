package provider

import (
	"slices"
	"testing"
)

// The members kept for the group's rules (Group.RuleOnly, #2101) are its own
// members, each once, and go where a member goes: renamed with it and with
// its provider, gone with it, shared and imported with the group.
func TestRuleOnlyFollowsItsMember(t *testing.T) {
	fastHome(t)
	if err := SaveGroup(Group{ID: "f", Name: "F", Members: []string{"oa/gpt-6.1-sol", "an/claude-opus-5-5", "an/claude-sonnet-5"},
		RuleOnly: []string{"an/claude-sonnet-5", "an/claude-sonnet-5", "an/gone", "an/claude-opus-5-5"},
		Rules:    []Rule{{Use: "an/claude-sonnet-5", Tokens: 1000}, {Use: "an/claude-opus-5-5", Pause: true, Agents: []string{"codex"}}}}); err != nil {
		t.Fatal(err)
	}
	has := func(when string, want ...string) Group {
		t.Helper()
		g, _, _ := FindGroup("group/f")
		if !slices.Equal(g.RuleOnly, want) {
			t.Fatalf("%s: %v, want %v", when, g.RuleOnly, want)
		}
		return g
	}
	g := has("saved", "an/claude-sonnet-5", "an/claude-opus-5-5")
	// a pause rule sends nothing to its model
	if un := g.Unruled(); !slices.Equal(un, []string{"an/claude-opus-5-5"}) {
		t.Fatalf("no rule names %v", un)
	}
	g.RenameMember("an/claude-sonnet-5", "an/claude-sonnet-5:low")
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := Rename("an", "anthropic"); err != nil {
		t.Fatal(err)
	}
	g = has("renamed", "anthropic/claude-sonnet-5:low", "anthropic/claude-opus-5-5")

	text, err := ShareGroup("f")
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteGroup("f"); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportGroup(text); err != nil {
		t.Fatal(err)
	}
	g = has("shared and imported", "anthropic/claude-sonnet-5:low", "anthropic/claude-opus-5-5")

	g.Members = g.Members[:2]
	g.Rules = nil
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	has("a member removed", "anthropic/claude-opus-5-5")
	// a group's copy shares no list with the saved one
	g.RuleOnly[0] = "x"
	has("a caller's change", "anthropic/claude-opus-5-5")
}

// What a group keeps for its rules is out unless they name it; one whose
// rules aren't looked at yet stays; a model the group has twice stays at
// the place that isn't kept; by hand, nothing is kept.
func TestRuleOnlyOut(t *testing.T) {
	fastHome(t)
	save := func(g Group) {
		t.Helper()
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	const cheap, best = "an/claude-sonnet-5", "oa/gpt-6.1-sol"
	rule := []Rule{{Use: cheap, Tokens: 1000}}
	save(Group{ID: "in", Name: "In", Members: []string{cheap, best}, RuleOnly: []string{cheap}, Rules: rule, Routing: Ordered})
	save(Group{ID: "out", Name: "Out", Members: []string{"group/in"}, Routing: Ordered})
	save(Group{ID: "both", Name: "Both", Members: []string{"group/in", cheap}, Routing: Ordered})
	save(Group{ID: "hand", Name: "Hand", Members: []string{cheap, best}, RuleOnly: []string{cheap}, Rules: rule, Routing: Manual, Pick: cheap})
	named := func(at string, uses ...string) RuleUses {
		return func(way []string) ([]string, bool) {
			if len(way) == 0 && at == "" || len(way) == 1 && way[0] == at {
				return uses, true
			}
			return nil, true
		}
	}
	unseen := func(way []string) ([]string, bool) { return nil, len(way) == 0 }
	for _, c := range []struct {
		name, id string
		uses     RuleUses
		keep     []string
		out      []RuleOnly
	}{
		{"no rule", "in", NoRules, []string{best}, []RuleOnly{{Member: cheap, Use: cheap}}},
		{"its rule", "in", named("", cheap), []string{cheap, best}, nil},
		{"another's rule", "in", named("", best), []string{best}, []RuleOnly{{Member: cheap, Use: cheap}}},
		{"inside, no rule", "out", NoRules, []string{best}, []RuleOnly{{Member: cheap, Group: "in", Use: cheap}}},
		{"inside, not looked at", "out", unseen, []string{cheap, best}, nil},
		{"inside, its rule", "out", named("group/in", cheap), []string{cheap, best}, nil},
		{"inside, the outer names the group", "out", named("", "group/in"), []string{best}, []RuleOnly{{Member: cheap, Group: "in", Use: cheap}}},
		{"inside, the outer names the model", "out", named("", cheap), []string{cheap, best}, nil},
		{"in it twice", "both", NoRules, []string{best, cheap}, nil},
		{"by hand", "hand", NoRules, []string{cheap}, nil},
	} {
		g, ms, ok := FindGroup("group/" + c.id)
		if !ok {
			t.Fatalf("%s: no group", c.name)
		}
		kept, out := RuleOnlyOut(g, ms, c.uses)
		var ids []string
		for _, m := range kept {
			ids = append(ids, m.Provider.ID+"/"+m.Model)
		}
		if !slices.Equal(ids, c.keep) || !slices.Equal(out, c.out) {
			t.Errorf("%s: kept %v out %+v, want %v %+v", c.name, ids, out, c.keep, c.out)
		}
	}
}
