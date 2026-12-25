package provider

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"testing"
)

// away is a group whose patterns take a provider "far" that this magpie
// may not have, with something said of its models everywhere a group
// says something of a model.
func awayGroup() Group {
	return Group{ID: "ours", Name: "Ours", Match: []string{"near/*", "far/*"}, Routing: Weighted, Affinity: "session",
		Placed:  []string{"far/big", "near/a", "far/small", "near/b"},
		Weights: map[string]int{"far/big": 5, "near/a": 2},
		Caps:    map[string]int{"far/big": 3},
		Off:     []string{"far/small"}, Review: "far/big",
		EffortMaps: map[string]map[string]string{"far/big": {"low": "high"}},
		Rules: []Rule{
			{Use: "far/big", Tokens: 50000},
			{Use: "near/a", More: []string{"far/small"}, Images: true},
			{Use: "far/small", Pause: true, Agents: []string{"codex"}},
		}}
}

func nearProvider() Provider {
	return Provider{ID: "near", Name: "Near", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"a", "b"}}
}

func farProvider() Provider {
	return Provider{ID: "far", Name: "Far", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}
}

func groupText(t *testing.T, id string) string {
	t.Helper()
	text, err := ShareGroup(id)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// NG_shiyu on X keeps one shared group, its models found by patterns, on
// two computers, one of them a provider short. What the group says of
// that provider's models survives being imported, saved and shared from
// there, and holds again once the provider is there.
func TestPatternModelsAwayKeepWhatIsSaid(t *testing.T) {
	shareHome(t, nearProvider(), farProvider())
	if err := SaveGroup(awayGroup()); err != nil {
		t.Fatal(err)
	}
	fromA := groupText(t, "ours")

	shareHome(t, nearProvider())
	res, err := ImportGroup(fromA)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rules != 0 || len(res.Missing) != 0 {
		t.Fatalf("left out on import: %+v", res)
	}
	if got := groupText(t, "ours"); got != fromA {
		t.Fatalf("imported where far isn't, it reads\n%s\nnot\n%s", got, fromA)
	}
	g := sharedAt(t, "ours")
	if !slices.Equal(g.Members, []string{"near/a", "near/b"}) {
		t.Fatalf("members: %v", g.Members)
	}
	// saved as it was read, and as the Routing page's editor sends it: the
	// members here in their order, nothing of the order of those away
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g.Placed = slices.Clone(g.Members)
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if got := groupText(t, "ours"); got != fromA {
		t.Fatalf("saved there with nothing changed, it reads\n%s\nnot\n%s", got, fromA)
	}
	// a change made there is that change alone: near/b dragged first
	g = sharedAt(t, "ours")
	g.Placed = []string{"near/b", "near/a"}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g = sharedAt(t, "ours")
	if want := []string{"far/big", "near/b", "near/a", "far/small"}; !slices.Equal(g.Placed, want) {
		t.Fatalf("placed: %v, not %v", g.Placed, want)
	}
	// the provider is added: its models are members again, in their place,
	// with their weight
	if err := Save(farProvider()); err != nil {
		t.Fatal(err)
	}
	g = sharedAt(t, "ours")
	if want := []string{"far/big", "near/b", "near/a", "far/small"}; !slices.Equal(g.Members, want) {
		t.Fatalf("members with far back: %v, not %v", g.Members, want)
	}
	if want := (map[string]int{"far/big": 5, "near/a": 2}); !maps.Equal(g.Weights, want) || len(g.Rules) != 3 || g.Review != "far/big" || !slices.Equal(g.Off, []string{"far/small"}) {
		t.Fatalf("with far back: %+v", g)
	}
}

// What a group says of a model goes with the pattern that took it, and a
// rule can't send to a model no pattern takes; one the group names itself
// stays its member, here or not, as before.
func TestAwayModelNeedsItsPattern(t *testing.T) {
	shareHome(t, nearProvider())
	g := awayGroup()
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g.Match = []string{"near/*"}
	var gone *RuleGone
	if err := SaveGroup(g); !errors.As(err, &gone) || gone.N != 1 || gone.Model != "far/big" {
		t.Fatalf("a rule to a model no pattern takes: %v", err)
	}
	g.Rules = nil
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g = sharedAt(t, "ours")
	if len(g.Off)+len(g.Caps)+len(g.EffortMaps) != 0 || g.Review != "" || !maps.Equal(g.Weights, map[string]int{"near/a": 2}) || len(g.Placed) != 0 {
		t.Fatalf("the pattern taken out, it still says of its models: %+v", g)
	}
	// every member here off is refused, whatever is away
	g = awayGroup()
	g.Rules, g.Off = nil, []string{"near/a", "near/b"}
	if err := SaveGroup(g); err == nil {
		t.Fatal("saved with every member here off")
	}
	// named: a member as it always was, and shared as one
	g = Group{ID: "named", Name: "Named", Members: []string{"near/a", "far/big"}, Rules: []Rule{{Use: "far/big", Tokens: 9}}}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if g = sharedAt(t, "named"); !slices.Equal(g.Members, []string{"near/a", "far/big"}) {
		t.Fatalf("members: %v", g.Members)
	}
}

// A shared group's weights and order of models found by a pattern came
// here with none of them, though every model was here.
func TestImportKeepsPatternModelsWeights(t *testing.T) {
	shareHome(t, nearProvider(), farProvider())
	if err := SaveGroup(awayGroup()); err != nil {
		t.Fatal(err)
	}
	s, err := ReadShared(groupText(t, "ours"))
	if err != nil {
		t.Fatal(err)
	}
	plan, _, err := planShared(s, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(plan.Weights)
	b, _ := json.Marshal(awayGroup().Weights)
	if string(a) != string(b) || !slices.Equal(plan.Off, []string{"far/small"}) || plan.Review != "far/big" || len(plan.Placed) != 4 {
		t.Fatalf("imported: %+v", plan)
	}
}
