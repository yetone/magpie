package provider

import (
	"maps"
	"strings"
	"testing"
)

// A group's caps on its members (sloceanxc on X) are kept under the
// member as Members spells it: a member typed :fast, a cap of 0 left out,
// one not in the group dropped, and one outside 1 to 1000 refused. The
// cap follows its member when its effort, its provider's id or a group in
// it is renamed, and when the group is shared to another magpie.
func TestSaveGroupCaps(t *testing.T) {
	fastHome(t)
	caps := func(id string) map[string]int {
		t.Helper()
		g, _, ok := FindGroup(GroupPrefix + id)
		if !ok {
			t.Fatalf("no group %s", id)
		}
		return g.Caps
	}
	if err := SaveGroup(Group{ID: "in", Name: "In", Members: []string{"rl/claude-opus-5-5", "an/claude-sonnet-5"}}); err != nil {
		t.Fatal(err)
	}
	g := Group{ID: "held", Name: "Held",
		Members: []string{"oa/gpt-6.1-sol:high:fast", "rl/gpt-6.1-sol", "an/claude-opus-5-5", "group/in"},
		Caps:    map[string]int{"oa/gpt-6.1-sol:high:fast": 3, "rl/gpt-6.1-sol": 1, "an/claude-opus-5-5": 0, "group/in": 7, "an/claude-sonnet-5": 9}}
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	saved, _, _ := FindGroup(GroupPrefix + "held")
	if want := map[string]int{"oa/gpt-6.1-sol:high": 3, "rl/gpt-6.1-sol": 1, "group/in": 7}; !maps.Equal(saved.Caps, want) {
		t.Fatalf("caps %v, want %v", saved.Caps, want)
	}
	if saved.MemberCap("an/claude-opus-5-5") != 0 || saved.MemberCap("oa/gpt-6.1-sol:high") != 3 {
		t.Fatalf("member caps %d %d", saved.MemberCap("an/claude-opus-5-5"), saved.MemberCap("oa/gpt-6.1-sol:high"))
	}
	for _, n := range []int{-1, MaxMemberCap + 1} {
		bad := saved
		bad.Caps = map[string]int{"rl/gpt-6.1-sol": n}
		if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "cap") {
			t.Fatalf("cap %d: %v", n, err)
		}
	}

	saved.RenameMember("oa/gpt-6.1-sol:high", "oa/gpt-6.1-sol:low")
	if saved.MemberCap("oa/gpt-6.1-sol:low") != 3 || saved.MemberCap("oa/gpt-6.1-sol:high") != 0 {
		t.Fatalf("after RenameMember %v", saved.Caps)
	}
	saved.SetMemberCap("rl/gpt-6.1-sol", 2)
	saved.SetMemberCap("group/in", 0)
	if err := SaveGroup(saved); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"oa/gpt-6.1-sol:low": 3, "rl/gpt-6.1-sol": 2}; !maps.Equal(caps("held"), want) {
		t.Fatalf("after SetMemberCap %v, want %v", caps("held"), want)
	}

	if err := Rename("rl", "relay"); err != nil {
		t.Fatal(err)
	}
	saved, _, _ = FindGroup(GroupPrefix + "held")
	saved.SetMemberCap("group/in", 4)
	if err := SaveGroup(saved); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("in", "inner"); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"oa/gpt-6.1-sol:low": 3, "relay/gpt-6.1-sol": 2, "group/inner": 4}; !maps.Equal(caps("held"), want) {
		t.Fatalf("after the renames %v, want %v", caps("held"), want)
	}

	// a member taken out takes its cap with it
	saved, _, _ = FindGroup(GroupPrefix + "held")
	saved.Members = []string{"oa/gpt-6.1-sol:low", "group/inner"}
	if err := SaveGroup(saved); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"oa/gpt-6.1-sol:low": 3, "group/inner": 4}; !maps.Equal(caps("held"), want) {
		t.Fatalf("after a member left %v, want %v", caps("held"), want)
	}

	text, err := ShareGroup("held")
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteGroup("held"); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportGroup(text); err != nil {
		t.Fatal(err)
	}
	var back Group
	for _, x := range Groups() {
		if x.Name == "Held" {
			back = x
		}
	}
	if back.MemberCap("oa/gpt-6.1-sol:low") != 3 || back.MemberCap("group/inner") != 4 {
		t.Fatalf("imported %v", back.Caps)
	}
}
