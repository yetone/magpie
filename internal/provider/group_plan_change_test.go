package provider

import (
	"slices"
	"testing"
)

// NG_shiyu on X: a newer version of a shared group, looked at on a computer
// that has one of its two providers, said nothing of what was new in it.
// The plan of a group that replaces one here has both, the group as it is
// and as it would be, for the page to say what changes; and says of every
// pattern whether anything here matches it, its provider here or not.
func TestPlanSaysWhatAReplaceChanges(t *testing.T) {
	shareHome(t, serving("plan", "a", "b"))
	first := SharedGroup{Version: 1, Group: Group{ID: "ours", Name: "Ours", Members: []string{"plan/a"}, Match: []string{"plan/*", "team/*"}}}
	res, err := ImportShared(first, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.NoMatch, []string{"team/*"}) {
		t.Errorf("matches nothing: %v", res.NoMatch)
	}
	if plan := PlanImport(first, nil, false); plan.Was != nil || plan.To != nil || plan.Replaces != "" {
		t.Errorf("a first import replaces %q, %+v, %+v", plan.Replaces, plan.Was, plan.To)
	}

	next := first
	next.Group.ID = res.ID
	next.Group.Members = []string{"plan/b", "plan/a", "team/x"}
	next.Group.Match = []string{"plan/*", "team/*", "plan/gone-*"}
	next.Group.Routing = Weighted
	plan := PlanImport(next, nil, true)
	if plan.Replaces != res.ID || plan.Was == nil || plan.To == nil {
		t.Fatalf("plan %+v", plan)
	}
	if !slices.Equal(plan.Was.Members, []string{"plan/a"}) || !slices.Equal(plan.To.Members, []string{"plan/b", "plan/a"}) || plan.Was.Routing == Weighted || plan.To.Routing != Weighted {
		t.Errorf("was %+v\n to %+v", plan.Was, plan.To)
	}
	if !slices.ContainsFunc(plan.Members, func(m PlanMember) bool { return m.Shared == "team/x" && m.Here == "" }) {
		t.Errorf("the missing one isn't said: %+v", plan.Members)
	}
	got := map[string]int{}
	for _, p := range plan.Patterns {
		got[p.Shared] = p.Models
	}
	if len(got) != 3 || got["plan/*"] != 2 || got["team/*"] != 0 || got["plan/gone-*"] != 0 {
		t.Errorf("patterns %v", got)
	}
	// looking changes nothing here
	if g := storedGroup(t, res.ID); !slices.Equal(g.Members, []string{"plan/a"}) || len(g.Match) != 2 {
		t.Errorf("the group is %+v", g)
	}
	res, err = ImportShared(next, nil, true)
	if err != nil || !slices.Equal(res.NoMatch, []string{"team/*", "plan/gone-*"}) || !slices.Equal(res.Missing, []string{"team/x"}) {
		t.Errorf("replaced: %+v, %v", res, err)
	}

	// none of its models here: no group it would be, and still which it
	// would replace
	next.Group.Members, next.Group.Match = []string{"team/x"}, nil
	if plan := PlanImport(next, nil, true); !plan.Empty || plan.To != nil || plan.Was == nil || plan.Replaces != res.ID {
		t.Errorf("plan of none here: %+v", plan)
	}
}
