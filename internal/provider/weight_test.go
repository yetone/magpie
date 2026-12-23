package provider

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// weightsKept is providers.json as it is on disk, for what an older magpie
// reads of it.
func weightsKept(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// oldWeights decodes providers.json as a magpie from before decimals does:
// every weight a whole number. A decimal in any of these fields makes it
// refuse the whole file.
func oldWeights(t *testing.T) (keys map[string]int, accounts, members map[string]int) {
	t.Helper()
	var f struct {
		Providers []struct {
			ID             string         `json:"id"`
			KeyWeight      int            `json:"keyWeight"`
			AccountWeights map[string]int `json:"accountWeights"`
			Keys           []struct {
				Key    string `json:"key"`
				Weight int    `json:"weight"`
			} `json:"keys"`
		} `json:"providers"`
		Groups []struct {
			ID      string         `json:"id"`
			Weights map[string]int `json:"weights"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(weightsKept(t)), &f); err != nil {
		t.Fatalf("an older magpie refuses providers.json: %v", err)
	}
	keys, accounts, members = map[string]int{}, map[string]int{}, map[string]int{}
	for _, p := range f.Providers {
		if p.KeyWeight != 0 {
			keys[p.ID] = p.KeyWeight
		}
		for _, k := range p.Keys {
			if k.Weight != 0 {
				keys[p.ID+"#"+k.Key] = k.Weight
			}
		}
		maps.Copy(accounts, p.AccountWeights)
	}
	for _, g := range f.Groups {
		for m, w := range g.Weights {
			members[g.ID+" "+m] = w
		}
	}
	return keys, accounts, members
}

// A weight takes one decimal place from 0.1 (whqtian on Discord wanted
// 0.1 to 0.9): a key's, an account's and a group member's are each read
// back as set, and an older magpie still reads the file, with their whole
// parts.
func TestDecimalWeightsKept(t *testing.T) {
	signIn(t) // me@example.com on codex
	if err := Save(Provider{ID: "wk", Name: "WK", Chat: "https://wk.example/v1", Key: "ka", Keys: []KeyAccount{{Key: "kb"}, {Key: "kc"}}, Models: []string{"m"}, Routing: Weighted}); err != nil {
		t.Fatal(err)
	}
	for k, w := range map[string]float64{"ka": 0.5, "kb": 2.5, "kc": 0.1} {
		if err := SetKeyWeight("wk", KeyID(k), w); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetAccountWeight("codex", "Me@Example.com", 0.3); err != nil {
		t.Fatal(err)
	}
	g := Group{ID: "spread", Name: "Spread", Members: []string{"wk/m", "wk/m:high"}, Routing: Weighted}
	g.SetMemberWeight("wk/m", 0.5)
	g.SetMemberWeight("wk/m:high", 12.5)
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}

	p, err := Find("wk")
	if err != nil {
		t.Fatal(err)
	}
	if p.FirstKeyWeight() != 0.5 || p.Keys[0].WeightOf() != 2.5 || p.Keys[1].WeightOf() != 0.1 {
		t.Fatalf("keys weigh %v %v %v, want 0.5 2.5 0.1", p.FirstKeyWeight(), p.Keys[0].WeightOf(), p.Keys[1].WeightOf())
	}
	if ks := p.KeyList(); ks[0].Weight != 0.5 || ks[1].Weight != 2.5 || ks[2].Weight != 0.1 {
		t.Fatalf("keys shown %+v", ks)
	}
	c, err := Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if w := c.AccountWeight("ME@example.com"); w != 0.3 {
		t.Fatalf("the account weighs %v, want 0.3", w)
	}
	if shown := c.AccountWeightsShown(); len(shown) != 1 || shown["me@example.com"] != 0.3 {
		t.Fatalf("accounts shown %v", shown)
	}
	saved, _, _ := FindGroup(GroupPrefix + "spread")
	if saved.MemberWeight("wk/m") != 0.5 || saved.MemberWeight("wk/m:high") != 12.5 {
		t.Fatalf("members weigh %v %v, want 0.5 12.5", saved.MemberWeight("wk/m"), saved.MemberWeight("wk/m:high"))
	}

	keys, accounts, members := oldWeights(t)
	if want := map[string]int{"wk#kb": 2}; !maps.Equal(keys, want) {
		t.Fatalf("an older magpie reads the keys as %v, want %v", keys, want)
	}
	if len(accounts) != 0 {
		t.Fatalf("an older magpie reads the accounts as %v, want none", accounts)
	}
	if want := map[string]int{"spread wk/m:high": 12}; !maps.Equal(members, want) {
		t.Fatalf("an older magpie reads the members as %v, want %v", members, want)
	}

	// Make first carries it, whole again leaves nothing of the decimal,
	// and 1 leaves nothing at all
	if err := UseKey("wk", KeyID("kb")); err != nil {
		t.Fatal(err)
	}
	if p, _ = Find("wk"); p.FirstKeyWeight() != 2.5 || p.Keys[0].WeightOf() != 0.5 {
		t.Fatalf("after Make first %v %v, want 2.5 0.5", p.FirstKeyWeight(), p.Keys[0].WeightOf())
	}
	for _, k := range []string{"ka", "kb", "kc"} {
		if err := SetKeyWeight("wk", KeyID(k), 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetAccountWeight("codex", "me@example.com", 1); err != nil {
		t.Fatal(err)
	}
	saved.SetMemberWeight("wk/m", 3)
	saved.SetMemberWeight("wk/m:high", 1)
	if err := SaveGroup(saved); err != nil {
		t.Fatal(err)
	}
	if b := weightsKept(t); strings.Contains(b, "eightTenths") || strings.Contains(b, "keyWeight") || strings.Contains(b, "accountWeights") {
		t.Fatalf("a whole weight left a decimal behind:\n%s", b)
	}
	if saved, _, _ = FindGroup(GroupPrefix + "spread"); saved.MemberWeight("wk/m") != 3 || saved.MemberWeight("wk/m:high") != 1 {
		t.Fatalf("members weigh %v %v, want 3 1", saved.MemberWeight("wk/m"), saved.MemberWeight("wk/m:high"))
	}
}

// Tenths that don't go with the whole part beside them were left there by
// an older magpie, which keeps only the field it knows: its edit wins.
func TestWeightEditedByAnOlderMagpie(t *testing.T) {
	for _, c := range []struct {
		whole, tenths int
		want          float64
	}{
		{0, 0, 1}, {3, 0, 3}, {0, 5, 0.5}, {1, 5, 0.5}, {0, 15, 1.5}, {2, 25, 2.5}, {999, 9999, 999.9},
		{4, 25, 4}, {2, 5, 2}, {0, 25, 1}, // set to 4, to 2 and back to 1 there
		{2, 20, 2}, {0, -5, 1}, {1000, 10005, 1000}, {-3, 0, 1}, // not a decimal, or out of range
	} {
		if got := joinWeight(c.whole, c.tenths); got != c.want {
			t.Errorf("%d with %d tenths weighs %v, want %v", c.whole, c.tenths, got, c.want)
		}
	}
	for _, w := range []float64{0.1, 0.5, 0.9, 1, 1.1, 2, 2.5, 29.7, 999.9, 1000} {
		if got := joinWeight(splitWeight(w)); got != w {
			t.Errorf("%v is kept as %v", w, got)
		}
	}
}

// What a user types is a number from 0.1 to 1000 with at most one decimal,
// with a point or a comma.
func TestParseWeight(t *testing.T) {
	for s, want := range map[string]float64{"3": 3, "0.5": 0.5, "0,5": 0.5, " 2.5 ": 2.5, "0.1": 0.1, "1000": 1000, "default": 1, "-": 1, "0": 1} {
		if got, err := ParseWeight(s); err != nil || got != want {
			t.Errorf("%q is %v, %v; want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"", "0.05", "0.55", "0.0", "1000.1", "1001", "-2", "1e2", "NaN", "Inf", "lots"} {
		if got, err := ParseWeight(s); err == nil {
			t.Errorf("%q taken as %v", s, got)
		}
	}
	for w, want := range map[float64]string{0.5: "0.5", 3: "3", 12.5: "12.5", 0.1 + 0.2: "0.3"} {
		if got := FormatWeight(w); got != want {
			t.Errorf("%v reads %q, want %q", w, got, want)
		}
	}
}

// A group's decimal weights go where its whole ones do: with a member whose
// effort, provider or group is renamed, to another magpie in a share, and
// a member no longer in the group drops its own.
func TestDecimalMemberWeightsFollow(t *testing.T) {
	fastHome(t)
	if err := SaveGroup(Group{ID: "in", Name: "In", Members: []string{"rl/claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	g := Group{ID: "spread", Name: "Spread", Routing: Weighted, Members: []string{"oa/gpt-6.1-sol:high:fast", "rl/gpt-6.1-sol", "group/in"},
		WeightTenths: map[string]int{"oa/gpt-6.1-sol:high:fast": 5, "group/in": 7, "an/claude-sonnet-5": 9}}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	find := func() Group {
		t.Helper()
		g, _, ok := FindGroup(GroupPrefix + "spread")
		if !ok {
			t.Fatal("no group spread")
		}
		return g
	}
	g = find()
	if want := map[string]int{"oa/gpt-6.1-sol:high": 5, "group/in": 7}; !maps.Equal(g.WeightTenths, want) || len(g.Weights) != 0 {
		t.Fatalf("saved %v %v, want %v", g.Weights, g.WeightTenths, want)
	}
	g.RenameMember("oa/gpt-6.1-sol:high", "oa/gpt-6.1-sol:low")
	g.SetMemberWeight("rl/gpt-6.1-sol", 2.5)
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := Rename("rl", "relay"); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("in", "inner"); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"oa/gpt-6.1-sol:low": 0.5, "relay/gpt-6.1-sol": 2.5, "group/inner": 0.7}
	weighs := func(g Group) map[string]float64 { return joinWeights(g.Weights, g.WeightTenths) }
	if got := weighs(find()); !maps.Equal(got, want) {
		t.Fatalf("after the renames %v, want %v", got, want)
	}

	text, err := ShareGroup("spread")
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteGroup("spread"); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportGroup(text); err != nil {
		t.Fatal(err)
	}
	var back Group
	for _, x := range Groups() {
		if x.Name == "Spread" {
			back = x
		}
	}
	if back.MemberWeight("oa/gpt-6.1-sol:low") != 0.5 || back.MemberWeight("relay/gpt-6.1-sol") != 2.5 {
		t.Fatalf("imported %v", weighs(back))
	}
}

// Providers folded into one keep their keys' decimal weights, and a group
// weighing them alike with a decimal is weighed so once they are one.
func TestFoldKeepsDecimalWeights(t *testing.T) {
	foldHome(t)
	first := nvidiaCopy("nvidia", "NVIDIA #001", "nvapi-1")
	first.KeyWeightTenths = 5
	two := nvidiaCopy("nvidia-2", "NVIDIA #002", "nvapi-2")
	two.KeyWeight, two.KeyWeightTenths = 2, 25
	saveAll(t, first, two)
	if err := SaveGroup(Group{ID: "top", Name: "Top", Members: []string{"nvidia/z-ai/glm-5.3", "nvidia-2/z-ai/glm-5.3"},
		WeightTenths: map[string]int{"nvidia/z-ai/glm-5.3": 5, "nvidia-2/z-ai/glm-5.3": 5}}); err != nil {
		t.Fatal(err)
	}
	if n, err := FoldCopies(); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	p, err := Find("nvidia")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Keys) != 1 || p.FirstKeyWeight() != 0.5 || p.Keys[0].WeightOf() != 2.5 {
		t.Fatalf("folded into %v and %+v", p.FirstKeyWeight(), p.Keys)
	}
	g, _, _ := FindGroup("group/top")
	if !slices.Equal(g.Members, []string{"nvidia/z-ai/glm-5.3"}) || g.MemberWeight("nvidia/z-ai/glm-5.3") != 0.5 {
		t.Fatalf("group %v weighs %v %v", g.Members, g.Weights, g.WeightTenths)
	}
}

// A model asked to draft a group writes a weight as a decimal, and is
// shown those of the group being changed as decimals.
func TestDraftGroupDecimalWeights(t *testing.T) {
	deepseekHome(t, "deepseek-v4-pro", "deepseek-v4-flash")
	const pro, flash = "deepseek/deepseek-v4-pro", "deepseek/deepseek-v4-flash"
	before := Group{ID: "mix", Name: "Mix", Members: []string{pro, flash}, Routing: Weighted, WeightTenths: map[string]int{pro: 5}}
	f := &fakeDrafter{answers: []string{
		`{"name": "Mix", "id": "mix", "members": ["` + pro + `", "` + flash + `"], "routing": "weight", "weights": {"` + pro + `": 0.04, "` + flash + `": 2.5}}`,
		`{"name": "Mix", "id": "mix", "members": ["` + pro + `", "` + flash + `"], "routing": "weight", "weights": {"` + pro + `": 0.2, "` + flash + `": 2.5}}`,
	}}
	d, err := DraftGroup(context.Background(), DraftAsk{Text: "fewer to pro", Before: &before}, f.ask)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.asked[0], `"`+pro+`":0.5`) && !strings.Contains(f.asked[0], `"`+pro+`": 0.5`) {
		t.Errorf("the group shown to the model doesn't weigh pro 0.5:\n%s", f.asked[0])
	}
	if d.Tries != 2 || d.Group.MemberWeight(pro) != 0.2 || d.Group.MemberWeight(flash) != 2.5 {
		t.Errorf("after %d tries they weigh %v and %v, want 0.2 (0.04 refused) and 2.5", d.Tries, d.Group.MemberWeight(pro), d.Group.MemberWeight(flash))
	}
}

// A copy without keys (a sync, a restore) leaves this computer's keys as
// they are, each at its weight.
func TestKeylessCopyKeepsDecimalWeights(t *testing.T) {
	here := Provider{ID: "wk", Key: "sk-one", KeyWeight: 2, KeyWeightTenths: 25, Keys: []KeyAccount{{Key: "sk-two", WeightTenths: 5}}}
	p := KeepSecrets(Provider{ID: "wk"}, here, true)
	if p.FirstKeyWeight() != 2.5 || p.Keys[0].WeightOf() != 0.5 {
		t.Fatalf("the keys weigh %v and %v, want 2.5 and 0.5", p.FirstKeyWeight(), p.Keys[0].WeightOf())
	}
}
