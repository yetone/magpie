package provider

import (
	"slices"
	"strings"
	"testing"
)

// linkedModels are the "provider/model" a group's members go to, sorted.
func linkedModels(t *testing.T, ref string) []string {
	t.Helper()
	_, ms, ok := FindGroup(ref)
	if !ok {
		t.Fatalf("no group %s", ref)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Provider.ID+"/"+m.Model)
	}
	slices.Sort(out)
	return out
}

func sortedOf(s ...string) []string { return sorted(s) }

// cheez_ai on X: a group of the user's holding found groups, DeepSeek V4.1
// Flash's ("group/auto-deepseek-v4-1-flash") among them, as it was saved
// before 2c96e9862f told DeepSeek V4.1 Flash's 1214 and 1017 releases
// apart. Their models went to groups of their own (auto-…-1214, -1017),
// and the group in the user's group kept only the 09-10 model's two: the
// release OpenCode Go, Ark and the Coding Plan serve was gone from it,
// unsaid. It stays linked: every model the found group had, the
// releases' groups' new ones too, in the user's group's own routing. A
// request to the found group itself still goes to that group alone.
func TestGroupInAGroupStaysLinkedThroughARelease(t *testing.T) {
	releaseHome(t,
		Provider{ID: "ocgo", Catalog: "opencode-go", Models: []string{"deepseek-v4.1-flash"}},
		Provider{ID: "ark", Catalog: "volcengine", Models: []string{"deepseek-v4-1-flash-261214", "deepseek-v4-1-flash-261017", "deepseek-v4-1-flash-260910"}},
		Provider{ID: "arkplan", Catalog: "volcengine-coding-plan, volcengine", Models: []string{"deepseek-v4.1-flash"}},
		Provider{ID: "relay", Models: []string{"DeepSeek-V4.1-Flash-1214", "deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "deepseek-flash"}},
		Provider{ID: "ds", Catalog: "deepseek", Models: []string{"deepseek-flash"}},
	)
	if err := SaveGroup(Group{ID: "flash", Name: "Flash", Routing: Cheapest, Members: []string{"group/auto-deepseek-v4-1-flash", "group/auto-deepseek-flash"}}); err != nil {
		t.Fatal(err)
	}
	want := sortedOf(
		// what DeepSeek V4.1 Flash's group was: the 09-10 model, and the
		// releases magpie read as it
		"ark/deepseek-v4-1-flash-260910", "relay/deepseek-v4.1-flash",
		"ocgo/deepseek-v4.1-flash", "ark/deepseek-v4-1-flash-261214", "arkplan/deepseek-v4.1-flash", "relay/DeepSeek-V4.1-Flash-1214",
		"ark/deepseek-v4-1-flash-261017", "relay/deepseek-v4.1-flash-1017",
		// DeepSeek Flash's
		"relay/deepseek-flash", "ds/deepseek-flash",
	)
	if got := linkedModels(t, "group/flash"); !slices.Equal(got, want) {
		t.Fatalf("Flash goes to %v\nwant %v", got, want)
	}
	// one member of the user's group: routed as Flash says, and its rows
	// say so (Path), whichever found group a model is in now
	_, ms, _ := FindGroup("group/flash")
	for _, m := range ms {
		if len(m.Path) != 2 || len(m.Via) != 1 || m.Via[0].Routing != Cheapest {
			t.Errorf("%s/%s: path %v, via %+v", m.Provider.ID, m.Model, m.Path, m.Via)
		}
	}
	if got := linkedModels(t, "group/auto-deepseek-v4-1-flash"); !slices.Equal(got, sortedOf("ark/deepseek-v4-1-flash-260910", "relay/deepseek-v4.1-flash")) {
		t.Errorf("a request to the 09-10 model's group goes to %v", got)
	}

	// a provider that comes to serve the release is in it
	if err := Save(Provider{ID: "relay2", Name: "relay2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"deepseek-v4.1-flash-1214"}}); err != nil {
		t.Fatal(err)
	}
	if got := linkedModels(t, "group/flash"); !slices.Contains(got, "relay2/deepseek-v4.1-flash-1214") {
		t.Errorf("relay2's 1214 is not in Flash: %v", got)
	}

	// the user's group changed: no found group is made theirs (stored),
	// and it is still linked
	if err := SaveGroup(Group{ID: "flash", Name: "Flash", Routing: Ordered, Members: []string{"group/auto-deepseek-flash", "group/auto-deepseek-v4-1-flash"}}); err != nil {
		t.Fatal(err)
	}
	for _, g := range storedFile().Groups {
		if strings.HasPrefix(g.ID, "auto-") {
			t.Errorf("saving Flash stored the found group %s: %+v", g.ID, g)
		}
	}
	if got := linkedModels(t, "group/flash"); !slices.Contains(got, "ocgo/deepseek-v4.1-flash") || !slices.Contains(got, "relay2/deepseek-v4.1-flash-1214") {
		t.Errorf("Flash changed lost its link: %v", got)
	}

	// a found group linked in it stays, as one named in it does: removed,
	// Flash would lose its models unsaid
	if err := DeleteGroup("auto-deepseek-v4-1-flash-1214"); err == nil || !strings.Contains(err.Error(), "Flash") {
		t.Errorf("removing the 1214 release's group Flash is linked to: %v", err)
	}
	if err := SetAutoGroups(false); err == nil || !strings.Contains(err.Error(), "Flash") {
		t.Errorf("found groups off under Flash: %v", err)
	}
}

// The group's own id gone: Ark's 1214 and OpenCode Go's deepseek-v4.1-flash
// were found as auto-deepseek-v4-1-flash, and are the release's group
// alone now. A group of the user's holding the old id has the release's
// models, and saves: it had been refused "magpie has no group", so the
// user could change nothing in it.
func TestGroupInAGroupWhoseIDIsGone(t *testing.T) {
	releaseHome(t,
		Provider{ID: "ocgo", Catalog: "opencode-go", Models: []string{"deepseek-v4.1-flash"}},
		Provider{ID: "ark", Catalog: "volcengine", Models: []string{"deepseek-v4-1-flash-261214"}},
		Provider{ID: "ds", Catalog: "deepseek", Models: []string{"deepseek-flash"}},
	)
	if slices.ContainsFunc(Groups(), func(g Group) bool { return g.ID == "auto-deepseek-v4-1-flash" }) {
		t.Fatal("the fixture still has auto-deepseek-v4-1-flash")
	}
	if err := SaveGroup(Group{ID: "flash", Name: "Flash", Members: []string{"group/auto-deepseek-v4-1-flash", "ds/deepseek-flash"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := linkedModels(t, "group/flash"), sortedOf("ocgo/deepseek-v4.1-flash", "ark/deepseek-v4-1-flash-261214", "ds/deepseek-flash"); !slices.Equal(got, want) {
		t.Fatalf("Flash goes to %v, want %v", got, want)
	}
	if g, on, ok := LinkedGroup("group/auto-deepseek-v4-1-flash"); !ok || on != 2 || g.ID != "auto-deepseek-v4-1-flash-1214" {
		t.Errorf("LinkedGroup = %s, %d, %v", g.ID, on, ok)
	}
	// a group it is in can't be in it: the loop is seen through the link
	if err := SaveGroup(Group{ID: "auto-deepseek-v4-1-flash-1214", Name: "Mine", Members: []string{"ocgo/deepseek-v4.1-flash", "group/flash"}}); err == nil {
		t.Error("the release's group saved with Flash in it, which has it in it")
	}
}

// A found group of two providers, one gone: with groups of one off it is
// no found group any more, and the group of the user's holding it lost
// its last model. It keeps it.
func TestGroupInAGroupDownToOneProvider(t *testing.T) {
	releaseHome(t,
		Provider{ID: "ark", Catalog: "volcengine", Models: []string{"deepseek-v4-1-flash-260910"}},
		Provider{ID: "relay", Models: []string{"deepseek-v4.1-flash"}},
		Provider{ID: "ds", Catalog: "deepseek", Models: []string{"deepseek-flash"}},
	)
	if err := SaveGroup(Group{ID: "flash", Name: "Flash", Members: []string{"group/auto-deepseek-v4-1-flash", "ds/deepseek-flash"}}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "relay", Name: "relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"other"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := linkedModels(t, "group/flash"), sortedOf("ark/deepseek-v4-1-flash-260910", "ds/deepseek-flash"); !slices.Equal(got, want) {
		t.Fatalf("Flash goes to %v, want %v", got, want)
	}
	// one the user kept out of found groups is in none of one either
	if err := SetAutoGroupSkip([]string{"ark"}); err != nil {
		t.Fatal(err)
	}
	if got := linkedModels(t, "group/flash"); !slices.Equal(got, []string{"ds/deepseek-flash"}) {
		t.Fatalf("Flash with ark kept out goes to %v", got)
	}
}
