package gateway

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A rule that names a member switched off in the group sends it nothing. It
// still matches: the next rule that matches decides, or the group's routing,
// as the group editor says on the rule (offInRule in the Routing page's
// client.js; SUSTYuxiao in #1915, #2101). A model switched off that a group
// in the group still has is found there (#625).
func TestRuleNamingAMemberSwitchedOff(t *testing.T) {
	low := func(use string, more ...string) provider.Rule {
		return provider.Rule{Use: use, More: more, Effort: "low"}
	}
	for _, c := range []struct {
		name          string
		members, off  []string
		innerDisabled bool
		rules         []provider.Rule
		want          string
	}{
		{"on", []string{"b/big", "a/small"}, nil, false, []provider.Rule{low("a/small")}, "ka"},
		{"off, no other rule: the group's routing", []string{"b/big", "a/small"}, []string{"a/small"}, false, []provider.Rule{low("a/small")}, "kb"},
		{"off, a later rule matches", []string{"b/big", "a/small", "group/inner"}, []string{"group/inner"}, false, []provider.Rule{low("group/inner"), low("a/small")}, "ka"},
		{"one of two off", []string{"b/big", "group/inner", "a/small"}, []string{"group/inner"}, false, []provider.Rule{low("group/inner", "a/small")}, "ka"},
		{"off, and in a group in the group", []string{"b/big", "a/small", "group/inner"}, []string{"a/small"}, false, []provider.Rule{low("a/small")}, "ka"},
		{"off, and in a group switched off", []string{"b/big", "a/small", "group/inner"}, []string{"a/small"}, true, []provider.Rule{low("a/small")}, "kb"},
		{"a group switched off itself", []string{"b/big", "group/inner"}, nil, true, []provider.Rule{low("group/inner")}, "kb"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := ruled(t)
			g := savedR(t)
			inner := provider.Group{ID: "inner", Name: "Inner", Members: []string{"a/small"}}
			if err := provider.SaveGroup(inner); err != nil {
				t.Fatal(err)
			}
			if c.innerDisabled { // SaveGroup keeps the switch as it is
				if err := provider.SwitchGroup("inner", false); err != nil {
					t.Fatal(err)
				}
			}
			if !slices.ContainsFunc(provider.Groups(), func(g provider.Group) bool { return g.ID == "inner" && g.Disabled == c.innerDisabled }) {
				t.Fatalf("inner isn't saved with its switch off = %v: %+v", c.innerDisabled, provider.Groups())
			}
			g.Routing, g.Members, g.Off, g.Rules = provider.Ordered, c.members, c.off, c.rules
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
			if g = savedR(t); !slices.Equal(g.Off, c.off) || len(g.Rules) != len(c.rules) {
				t.Fatalf("saved: off %v, rules %+v", g.Off, g.Rules)
			}
			if out, r := postOK(t, s, "s", chat("rename it", nil, 0, errand)); !strings.Contains(out, "from "+c.want) {
				t.Fatalf("answered %s, want %s: %+v", out, c.want, r.Group)
			}
		})
	}
}
