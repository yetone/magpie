package provider

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// A group shared at a link anyone opens (usemagpie.ai/g/…) names a
// provider the user added themselves "custom", in every field that names
// a member: what they called their relay is theirs. A preset keeps its
// built-in id, the model ids stay, and so does a group member.
func TestPublicGroupNamesOwnProvidersCustom(t *testing.T) {
	shareHome(t,
		Provider{ID: "myrelay", Name: "My Relay", Key: "sk-relay", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-6", "small"}},
		Provider{ID: "ds-work", Name: "DeepSeek (work)", Preset: "deepseek", Key: "sk-ds", Chat: "https://api.deepseek.com", Models: []string{"deepseek-v4"}},
	)
	if err := SaveGroup(Group{Name: "Inner", Members: []string{"myrelay/small"}}); err != nil {
		t.Fatal(err)
	}
	g := Group{Name: "Mixed", Routing: Ordered,
		Members:    []string{"myrelay/gpt-6:high", "ds-work/deepseek-v4", "group/inner"},
		Classifier: "myrelay/small", Fast: []string{"myrelay/gpt-6:high"}, Off: []string{"ds-work/deepseek-v4"},
		Weights: map[string]int{"myrelay/gpt-6:high": 3}, WeightTenths: map[string]int{"myrelay/gpt-6:high": 35, "ds-work/deepseek-v4": 5},
		Rules:  []Rule{{Use: "myrelay/gpt-6:high", Tokens: 50000}, {Use: "ds-work/deepseek-v4", Images: true}, {Use: "ds-work/deepseek-v4", Intent: "a quick question"}},
		Former: []string{"old-mixed"}, RoutedAt: time.Now()}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	s, err := PublicGroup("mixed")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s)
	for _, leak := range []string{"myrelay", "ds-work", "My Relay", "sk-", "127.0.0.1", "old-mixed", "routedAt"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the public group carries %q: %s", leak, raw)
		}
	}
	want := []string{"custom/gpt-6:high", "deepseek/deepseek-v4", "group/inner"}
	if !slices.Equal(s.Group.Members, want) {
		t.Errorf("members %v, want %v", s.Group.Members, want)
	}
	if s.Group.Classifier != "custom/small" || !slices.Equal(s.Group.Fast, []string{"custom/gpt-6:high"}) || !slices.Equal(s.Group.Off, []string{"deepseek/deepseek-v4"}) {
		t.Errorf("classifier %q, fast %v, off %v", s.Group.Classifier, s.Group.Fast, s.Group.Off)
	}
	if s.Group.MemberWeight("custom/gpt-6:high") != 3.5 || s.Group.MemberWeight("deepseek/deepseek-v4") != 0.5 || s.Group.Rules[0].Use != "custom/gpt-6:high" || s.Group.Rules[1].Use != "deepseek/deepseek-v4" {
		t.Errorf("weights %v %v, rules %+v", s.Group.Weights, s.Group.WeightTenths, s.Group.Rules)
	}
	// and the group here is as it was
	if here := sharedAt(t, "mixed"); !slices.Equal(here.Members, g.Members) {
		t.Errorf("sharing changed the group here: %v", here.Members)
	}
}

// Text shared from one magpie never carries the ids the group had there
// before a rename: here, a request asking one would mean another group.
func TestSharedGroupDropsFormerIDs(t *testing.T) {
	shareHome(t, Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x"}})
	if err := SaveGroup(Group{Name: "Mine", Members: []string{"a/x"}, Former: []string{"was-mine"}, RoutedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	text, err := ShareGroup("mine")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "was-mine") || strings.Contains(text, "routedAt") {
		t.Fatalf("shared text names the group's former id or when it was routed: %s", text)
	}
	s, _ := ReadShared(text)
	s.Group.Former = []string{"sneaked-in"}
	s.Group.ID = "other"
	res, err := ImportShared(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if g := sharedAt(t, res.ID); len(g.Former) != 0 {
		t.Errorf("an imported group answers to the sender's old ids %v", g.Former)
	}
}

// Before importing, the preview says each member as it would be here and
// saves nothing; the user may send a member to another provider's same
// model, or leave it out, and the import does what the preview showed.
func TestPlanImportThenUse(t *testing.T) {
	shareHome(t,
		Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}},
		Provider{ID: "b", Name: "B", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x"}},
	)
	s := SharedGroup{Magpie: ShareMark, Version: ShareVersion, Group: Group{ID: "shared", Name: "Shared", Routing: Ordered,
		Members: []string{"a/x", "custom/y", "zz/none"},
		Rules:   []Rule{{Use: "zz/none", Tokens: 1000}, {Use: "a/x", Images: true}}}}
	before := len(Groups())
	plan := PlanImport(s, nil, false)
	if len(Groups()) != before {
		t.Fatal("PlanImport saved a group")
	}
	if plan.Name != "Shared" || len(plan.Members) != 3 || plan.Rules != 2 || plan.Dropped != 1 || plan.Empty {
		t.Fatalf("plan %+v", plan)
	}
	m := plan.Members
	if m[0].Here != "a/x" || !slices.Contains(m[0].Same, "b/x") {
		t.Errorf("a/x is here, with b/x the same model: %+v", m[0])
	}
	if m[1].Here != "a/y" {
		t.Errorf("custom/y is a/y here, the one provider serving y: %+v", m[1])
	}
	if m[2].Here != "" {
		t.Errorf("zz/none is nowhere here: %+v", m[2])
	}

	use := map[string]string{"a/x": "b/x", "custom/y": ""}
	plan = PlanImport(s, use, false)
	if plan.Members[0].Here != "b/x" || plan.Members[1].Here != "" {
		t.Fatalf("the plan doesn't follow the user's picks: %+v", plan.Members)
	}
	res, err := ImportShared(s, use, false)
	if err != nil {
		t.Fatal(err)
	}
	g := sharedAt(t, res.ID)
	if !slices.Equal(g.Members, []string{"b/x"}) {
		t.Errorf("imported members %v, want [b/x]", g.Members)
	}
	if len(g.Rules) != 1 || g.Rules[0].Use != "b/x" {
		t.Errorf("the rule sending to a/x follows it to b/x: %+v", g.Rules)
	}
	// a pick that isn't here is no pick: the member is left out
	plan = PlanImport(s, map[string]string{"a/x": "q/nothing"}, false)
	if plan.Members[0].Here != "" {
		t.Errorf("a pick this magpie hasn't is %q, want left out", plan.Members[0].Here)
	}
	if here, of := SharedHere(Group{Members: []string{"a/x", "custom/y", "zz/none"}}, nil); here != 2 || of != 3 {
		t.Errorf("SharedHere = %d of %d, want 2 of 3", here, of)
	}
}

// Importing a newer version over the group it came from replaces that
// group: same id, nothing added beside it.
func TestImportSharedOverReplaces(t *testing.T) {
	shareHome(t, Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}})
	s := SharedGroup{Magpie: ShareMark, Version: ShareVersion, Group: Group{Name: "Theirs", Members: []string{"a/x"}}}
	res, err := ImportShared(s, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	n := len(Groups())
	s.Group.Members = []string{"a/x", "a/y"}
	s.Group.ID = res.ID
	if plan := PlanImport(s, nil, true); plan.Replaces != res.ID {
		t.Errorf("the plan doesn't say it replaces %s: %+v", res.ID, plan)
	}
	again, err := ImportShared(s, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != res.ID || !again.Replaced || len(Groups()) != n {
		t.Fatalf("over: %+v, groups %d → %d", again, n, len(Groups()))
	}
	if g := sharedAt(t, res.ID); !slices.Equal(g.Members, []string{"a/x", "a/y"}) {
		t.Errorf("members %v", g.Members)
	}
}

// So does a group whose models a pattern finds: each thing it says of one,
// not its members and rules alone (NG_shiyu on X, whose public group said
// custom/* and weighed the models as qoder-team/…).
func TestPublicGroupNamesPatternModelsCustom(t *testing.T) {
	shareHome(t, Provider{ID: "myrelay", Name: "My Relay", Key: "sk-relay", Chat: "http://127.0.0.1:1/v1", Models: []string{"a", "b", "c"}})
	if err := SaveGroup(Group{Name: "All", Match: []string{"myrelay/*"}, Routing: Weighted, Placed: []string{"myrelay/c", "myrelay/a", "myrelay/b"},
		Weights: map[string]int{"myrelay/a": 3, "myrelay/b": 2}, WeightTenths: map[string]int{"myrelay/b": 25}, Caps: map[string]int{"myrelay/a": 2},
		EffortMaps: map[string]map[string]string{"myrelay/a": {"low": "high"}}, Off: []string{"myrelay/c"}, Review: "myrelay/a", Pick: "myrelay/b",
		Rules: []Rule{{Use: "myrelay/a", More: []string{"myrelay/b"}, Tokens: 9}}}); err != nil {
		t.Fatal(err)
	}
	s, err := PublicGroup("all")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s)
	if strings.Contains(string(raw), "myrelay") {
		t.Errorf("the public group names the relay: %s", raw)
	}
	g := s.Group
	if g.MemberWeight("custom/a") != 3 || g.MemberWeight("custom/b") != 2.5 || g.Caps["custom/a"] != 2 || g.EffortMaps["custom/a"]["low"] != "high" ||
		!slices.Equal(g.Off, []string{"custom/c"}) || g.Review != "custom/a" || g.Rules[0].Use != "custom/a" {
		t.Errorf("not all it says of its models is there: %s", raw)
	}
	if here := sharedAt(t, "all"); here.MemberWeight("myrelay/a") != 3 || here.Review != "myrelay/a" {
		t.Errorf("sharing changed the group here: %+v", here)
	}
}

// On a computer a provider short (Group.away), the group shared again from
// there says no more of that provider than the one it came from: its
// user's own name for it is "custom", a built-in's id stays.
func TestPublicGroupNamesAwayProvidersCustom(t *testing.T) {
	shareHome(t, Provider{ID: "near", Name: "Near", Preset: "deepseek", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"a"}})
	if err := SaveGroup(Group{Name: "All", Members: []string{"near/a", "theirs/named"}, Match: []string{"myrelay/*", "claude/*", "openrouter/*", "*/glm-*"}, Routing: Weighted,
		Weights: map[string]int{"myrelay/a": 3, "claude/x": 4}, Rules: []Rule{{Use: "myrelay/a", Tokens: 9}, {Use: "openrouter/b", Images: true}}}); err != nil {
		t.Fatal(err)
	}
	s, err := PublicGroup("all")
	if err != nil {
		t.Fatal(err)
	}
	g := s.Group
	if !slices.Equal(g.Members, []string{"deepseek/a", "custom/named"}) || !slices.Equal(g.Match, []string{"custom/*", "claude/*", "openrouter/*", "*/glm-*"}) ||
		g.MemberWeight("custom/a") != 3 || g.MemberWeight("claude/x") != 4 || g.Rules[0].Use != "custom/a" || g.Rules[1].Use != "openrouter/b" {
		t.Errorf("shared from a computer without them: %+v", g)
	}
}

// The gallery counts what this magpie can serve: a member of a provider
// that is off, or lists no such model, isn't here unless another serves
// it; a pattern is here when a model is one it takes, whoever's it is; and
// one that says only whose models counts as none (NG_shiyu on X: 0/0).
func TestSharedHereCountsWhatIsServed(t *testing.T) {
	shareHome(t,
		Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "glm-5"}},
		Provider{ID: "off", Name: "Off", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "z"}, Off: true},
	)
	for _, c := range []struct {
		members, match []string
		here, of       int
		named          []string // as in its weights
	}{
		{nil, nil, 0, 0, nil},
		{[]string{"a/x", "theirs/x", "off/x"}, nil, 3, 3, nil},
		{[]string{"a/gone", "off/z", "theirs/none"}, nil, 0, 3, nil},
		{[]string{"a/x"}, []string{"a/*", "free:custom/*"}, 2, 3, nil}, // one pattern matches, one doesn't
		{nil, []string{"custom/*"}, 0, 0, nil},
		{nil, []string{"re:custom/.*", "free:custom/*", "re:("}, 0, 0, nil},
		{nil, []string{"off/*"}, 0, 1, nil}, // a provider here that serves none now
		{nil, []string{"a/*"}, 1, 1, nil},
		{nil, []string{"custom/glm-*", "re:custom/glm.*", "custom/gpt-*", "*/glm-*", "*/gpt-*"}, 1, 5, nil}, // the user's own provider isn't here
		{nil, []string{"free:custom/glm-*"}, 0, 1, nil},                                                     // none here is marked free
		{[]string{"theirs/x", "*/glm-*"}, []string{"custom/*", "custom/*"}, 2, 3, nil},                      // each pattern once
		// a clear stand-in is what the import takes: a, for theirs
		{[]string{"theirs/x", "theirs/glm-5"}, []string{"theirs/*", "free:theirs/*"}, 3, 4, nil},
		{nil, []string{"theirs/*"}, 1, 1, []string{"theirs/x", "theirs/glm-5"}},
		{nil, []string{"theirs/*"}, 0, 0, []string{"theirs/x", "theirs/none"}}, // half is no clear answer
	} {
		if here, of := SharedHere(Group{Members: c.members, Match: c.match, Placed: c.named}, nil); here != c.here || of != c.of {
			t.Errorf("%v %v: %d of %d, want %d of %d", c.members, c.match, here, of, c.here, c.of)
		}
		// the group's page dots each row and counts them: the same count
		s := SharedGroup{Magpie: ShareMark, Version: ShareVersion, Group: Group{Name: "Shared", Members: c.members, Match: c.match, Placed: c.named}}
		plan := PlanImport(s, WithPatterns(s, nil, nil, false), false)
		here, of := 0, len(plan.Members)+len(plan.Patterns)
		for _, m := range plan.Members {
			if m.Served {
				here++
			}
		}
		for _, p := range plan.Patterns {
			if p.Models > 0 {
				here++
			}
		}
		if here != c.here || c.of > 0 && of != c.of {
			t.Errorf("%v %v: its page has %d of %d, want %d of %d", c.members, c.match, here, of, c.here, c.of)
		}
	}
}

// A pattern over free models, and an expression that begins with its
// provider, name the provider as any other member does: a built-in's
// stays, the user's own is "custom", and "free:" and "re:" stay on.
func TestPublicMemberNamesPatterns(t *testing.T) {
	shareHome(t, Provider{ID: "myrelay", Name: "My Relay", Key: "sk-relay", Chat: "http://127.0.0.1:1/v1", Models: []string{"a"}})
	for ref, want := range map[string]string{
		"myrelay/*": "custom/*", "gone/*": "custom/*", "openrouter/*": "openrouter/*", "*/glm-*": "*/glm-*", "group/x": "group/x",
		"free:myrelay/*": "free:custom/*", "free:gone/*": "free:custom/*", "free:openrouter/*": "free:openrouter/*", "free:*": "free:*",
		"re:^myrelay/a": "re:^custom/a", "free:re:^myrelay/": "free:re:^custom/", "re:^openrouter/.*free$": "re:^openrouter/.*free$",
		"re:glm-(4|5)": "re:glm-(4|5)", "re:^(a|b)/c": "re:^(a|b)/c",
	} {
		if got := publicMember(ref); got != want {
			t.Errorf("%s is shared as %s, want %s", ref, got, want)
		}
	}
}
