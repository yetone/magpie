package provider

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

func serving(id string, models ...string) Provider {
	return Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}
}

// standIn shares a group of every model of the sharer's own provider, which
// goes by "custom" there, that names the models named of it.
func standIn(match string, named ...string) SharedGroup {
	g := Group{ID: "ours", Name: "Ours", Match: []string{match}, Routing: Weighted}
	for i, m := range named {
		g.Placed = append(g.Placed, "custom/"+m)
		g.SetMemberWeight("custom/"+m, float64(i+2))
	}
	return SharedGroup{Version: 1, Group: g}
}

// A group of "custom/*" matched nothing on a computer whose provider has
// another name, and its rules and weights went with it (NG_shiyu on X). The
// one provider here that serves most of the models the group names is taken
// in its place; when none clearly does, the pattern stays as written until
// the user says.
func TestWithPatternsTakesTheProviderThatServesThem(t *testing.T) {
	shareHome(t, serving("work", "a", "b", "c"), serving("home", "a", "z"), serving("far", "b", "z"))
	for name, c := range map[string]struct {
		s         SharedGroup
		use, kept map[string]string
		want      string // "" as written
		unsaid    bool   // WithPatterns says nothing of it
	}{
		"most of them":                     {s: standIn("custom/*", "a", "b", "c"), want: "work/*"},
		"more than half":                   {s: standIn("custom/*", "a", "c", "gone"), want: "work/*"},
		"half":                             {s: standIn("custom/*", "c", "gone"), unsaid: true},
		"none named":                       {s: standIn("custom/*"), unsaid: true},
		"two serve as many":                {s: standIn("custom/*", "z"), unsaid: true},
		"the user's pick":                  {s: standIn("custom/*", "a", "b"), use: map[string]string{"custom/*": "home/*"}, want: "home/*"},
		"the user leaves it":               {s: standIn("custom/*", "a", "b"), use: map[string]string{"custom/*": "custom/*"}},
		"what it was when it was added":    {s: standIn("custom/*", "a", "b"), kept: map[string]string{"custom/*": "home/*"}, want: "home/*"},
		"left as it was when it was added": {s: standIn("custom/*", "a", "b"), kept: map[string]string{"custom/*": "custom/*"}},
		"a pick over what it was":          {s: standIn("custom/*", "a"), use: map[string]string{"custom/*": "far/*"}, kept: map[string]string{"custom/*": "home/*"}, want: "far/*"},
		"some of the provider's":           {s: standIn("custom/a*", "a", "b"), want: "work/a*"},
		"its free ones":                    {s: standIn("free:custom/*", "a", "b"), unsaid: true}, // none of theirs is free
		"an expression":                    {s: standIn("re:^custom/(a|b)$", "a", "b"), want: "re:^work/(a|b)$"},
		"an expression of any provider":    {s: standIn("re:/a$", "a", "b"), unsaid: true},
		"a provider that is here":          {s: standIn("work/*", "a"), unsaid: true},
		"not the same pattern of another":  {s: standIn("custom/*", "gone"), use: map[string]string{"custom/*": "work/a"}},
	} {
		t.Run(name, func(t *testing.T) {
			pattern := c.s.Group.Match[0]
			use := WithPatterns(c.s, c.use, c.kept, false)
			if _, said := use[pattern]; said == c.unsaid {
				t.Errorf("says %v of %s", use, pattern)
			}
			want := c.want
			if want == "" {
				want = pattern
			}
			plan := PlanImport(c.s, use, false)
			res, err := ImportShared(c.s, use, false)
			if err != nil {
				t.Fatal(err)
			}
			g := storedGroup(t, res.ID)
			if !slices.Equal(g.Match, []string{want}) || !slices.Equal(plan.Match, g.Match) {
				t.Errorf("matches %v, planned %v, want %s", g.Match, plan.Match, want)
			}
			if i := slices.IndexFunc(plan.Patterns, func(p PlanPattern) bool { return p.Shared == pattern }); i >= 0 && plan.Patterns[i].Here != want {
				t.Errorf("the plan says %+v", plan.Patterns[i])
			}
			if !c.unsaid && c.use["custom/*"] != "work/a" && !maps.Equal(res.Patterns, map[string]string{pattern: want}) {
				t.Errorf("keeps %v", res.Patterns)
			}
			if err := DeleteGroup(res.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// What the group says of the models, their order, weights and rules, is
// said of the ones that stand in; of one the provider doesn't list, for
// when it does.
func TestStandInKeepsWhatIsSaidOfItsModels(t *testing.T) {
	shareHome(t, serving("work", "a", "b", "vendor/c"))
	s := standIn("custom/*", "c", "a", "gone")
	s.Group.Rules = []Rule{{Use: "custom/a", Tokens: 9}}
	s.Group.Off = []string{"custom/b"}
	res, err := ImportShared(s, WithPatterns(s, nil, nil, false), false)
	if err != nil {
		t.Fatal(err)
	}
	g := storedGroup(t, res.ID)
	if !slices.Equal(g.Placed, []string{"work/vendor/c", "work/a", "work/b"}) || g.MemberWeight("work/vendor/c") != 2 || g.MemberWeight("work/a") != 3 || g.MemberWeight("work/gone") != 4 ||
		!slices.Equal(g.Off, []string{"work/b"}) || len(g.Rules) != 1 || g.Rules[0].Use != "work/a" || res.Rules != 0 {
		t.Errorf("placed %v, weights %v %v, off %v, rules %+v, %d left out", g.Placed, g.Weights, g.WeightTenths, g.Off, g.Rules, res.Rules)
	}
	if !slices.Contains(res.Instead, "custom/* → work/*") || res.NoMatch != nil {
		t.Errorf("says %v, matches nothing %v", res.Instead, res.NoMatch)
	}
	plan := PlanImport(standIn("custom/*"), nil, false)
	if p := plan.Patterns; len(p) != 1 || p[0].Here != "custom/*" || p[0].Models != 0 || len(p[0].Picks) != 1 || p[0].Picks[0].Pattern != "work/*" || p[0].Picks[0].Models != 3 || p[0].Picks[0].Name != "WORK" {
		t.Errorf("plan %+v", p)
	}
	// the page goes over the members: a group of patterns alone has none
	if raw, _ := json.Marshal(plan); !strings.Contains(string(raw), `"members":[]`) {
		t.Errorf("%s", raw)
	}
	left, err := ImportShared(standIn("custom/*"), nil, false)
	if err != nil || !slices.Equal(left.NoMatch, []string{"custom/*"}) || len(left.Instead) != 0 {
		t.Errorf("left as written: %+v, %v", left, err)
	}
}

// A later version is taken with the provider the group has for the one it
// names: what the user picked, though another serves more of its models by
// now, and one that is off. The share's own pattern doesn't come back.
func TestUpdateKeepsTheStandIn(t *testing.T) {
	shareHome(t, serving("work", "a", "b"), serving("home", "a"))
	first := standIn("custom/*", "a", "b")
	res, err := ImportShared(first, map[string]string{"custom/*": "home/*"}, false)
	if err != nil {
		t.Fatal(err)
	}
	next := standIn("custom/*", "a", "b", "c")
	next.Group.ID = res.ID
	next.Group.Match = append(next.Group.Match, "openrouter/x-*")
	again := func(want ...string) {
		t.Helper()
		got, err := ImportShared(next, WithPatterns(next, nil, res.Patterns, true), true)
		if err != nil || !got.Replaced {
			t.Fatalf("%+v, %v", got, err)
		}
		if g := storedGroup(t, res.ID); !slices.Equal(g.Match, want) || g.MemberWeight("home/a") != 2 || g.MemberWeight("home/c") != 4 {
			t.Errorf("matches %v, weights %v %v", g.Match, g.Weights, g.WeightTenths)
		}
	}
	again("home/*", "openrouter/x-*")
	if err := SetOff("home", true); err != nil {
		t.Fatal(err)
	}
	again("home/*", "openrouter/x-*")
}

// The user's own group read back from its share has its own providers
// again, which the share calls "custom", with nothing kept of an import.
func TestReplacingTheUsersGroupKeepsItsPatterns(t *testing.T) {
	shareHome(t, serving("work", "a", "b"), serving("home", "a", "b", "c"))
	if err := SaveGroup(Group{ID: "ours", Name: "Ours", Match: []string{"work/*"}, Placed: []string{"work/b", "work/a"}}); err != nil {
		t.Fatal(err)
	}
	s, err := PublicGroup("ours")
	if err != nil {
		t.Fatal(err)
	}
	s.Group.Placed = []string{"custom/a", "custom/b", "custom/c"}
	if _, err := ImportShared(s, WithPatterns(s, nil, nil, true), true); err != nil {
		t.Fatal(err)
	}
	if g := oursNow(t); !slices.Equal(g.Match, []string{"work/*"}) || !slices.Equal(g.Members, []string{"work/a", "work/b"}) {
		t.Errorf("matches %v, its models %v", g.Match, g.Members)
	}
}
