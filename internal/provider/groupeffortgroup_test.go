package provider

import (
	"maps"
	"strings"
	"testing"
)

// membersAt is a group's members as "model@effort", in its order.
func membersAt(t *testing.T, id string) string {
	t.Helper()
	_, ms, ok := FindGroup(GroupPrefix + id)
	if !ok {
		t.Fatalf("no group %s", id)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Provider.ID+"/"+m.Model+"@"+m.Effort+strings.Join(m.Levels, "+"))
	}
	return strings.Join(out, " ")
}

// A group in the group set at a level (tmr11235 on X) has every model
// reached through it asked for that level, over the efforts its own
// members are fixed at or follow; the nested group used on its own, or
// through a member that follows it, reasons as it says. Through two
// groups, the outermost one's level is the one asked.
func TestGroupEffortFixesNestedMembers(t *testing.T) {
	effortHome(t)
	for _, g := range []Group{
		{ID: "inner", Name: "Inner", Members: []string{"a/m:high", "a/n", "ol/qwen:7b:low+medium"}},
		{ID: "top", Name: "Top", Members: []string{"group/inner"}, GroupEfforts: map[string]string{"group/inner": "LOW"}},
		{ID: "follows", Name: "Follows", Members: []string{"group/inner"}},
		{ID: "mid", Name: "Mid", Members: []string{"group/inner"}, GroupEfforts: map[string]string{"group/inner": "max"}},
		{ID: "outer", Name: "Outer", Members: []string{"group/mid"}, GroupEfforts: map[string]string{"group/mid": "minimal"}},
		{ID: "outer-follows", Name: "Outer follows", Members: []string{"group/mid"}},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(g.ID, err)
		}
	}
	for id, want := range map[string]string{
		"inner":         "a/m@high a/n@ ol/qwen:7b@low+medium",
		"follows":       "a/m@high a/n@ ol/qwen:7b@low+medium",
		"top":           "a/m@low a/n@low ol/qwen:7b@low",
		"mid":           "a/m@max a/n@max ol/qwen:7b@max",
		"outer":         "a/m@minimal a/n@minimal ol/qwen:7b@minimal",
		"outer-follows": "a/m@max a/n@max ol/qwen:7b@max",
	} {
		if got := membersAt(t, id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	// the group's offered levels: one fixed level, as a model member's
	if e, ok := entryOfGroup(t, "top"); ok && strings.Join(e.Efforts, ",") != "low" {
		t.Errorf("top offers %v", e.Efforts)
	}
}

func entryOfGroup(t *testing.T, id string) (Entry, bool) {
	t.Helper()
	for _, e := range Catalog() {
		if e.ID == GroupPrefix+id {
			return e, true
		}
	}
	t.Errorf("no entry for group %s", id)
	return Entry{}, false
}

// GroupEfforts are kept under the groups in the group as Members spells
// them: one for a model member or a group not in it is dropped, an empty
// one (following the group) left out, one at a level magpie doesn't know
// refused. They follow the group when it is renamed, leave with it, and
// go with the group when it is shared.
func TestSaveGroupEfforts(t *testing.T) {
	effortHome(t)
	levels := func(id string) map[string]string {
		t.Helper()
		g, _, ok := FindGroup(GroupPrefix + id)
		if !ok {
			t.Fatalf("no group %s", id)
		}
		return g.GroupEfforts
	}
	for _, g := range []Group{
		{ID: "in", Name: "In", Members: []string{"a/m", "a/n"}},
		{ID: "two", Name: "Two", Members: []string{"a/n"}},
	} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	held := Group{ID: "held", Name: "Held", Members: []string{"a/m", "group/in", "group/two"},
		GroupEfforts: map[string]string{"group/in": " High ", "group/two": "", "a/m": "low", "group/gone": "low"}}
	if err := SaveGroup(held); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"group/in": "high"}; !maps.Equal(levels("held"), want) {
		t.Fatalf("saved %v, want %v", levels("held"), want)
	}
	bad := held
	bad.GroupEfforts = map[string]string{"group/in": "ultra"}
	if err := SaveGroup(bad); err == nil || !strings.Contains(err.Error(), "group/in") {
		t.Fatalf("a level magpie doesn't know: %v", err)
	}

	if err := RenameGroup("in", "inner"); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"group/inner": "high"}; !maps.Equal(levels("held"), want) {
		t.Fatalf("after RenameGroup %v, want %v", levels("held"), want)
	}
	if got := membersAt(t, "held"); got != "a/m@ a/m@high a/n@high a/n@" {
		t.Fatalf("held routes %s", got)
	}

	text, err := ShareGroup("held")
	if err != nil {
		t.Fatal(err)
	}
	saved, _, _ := FindGroup(GroupPrefix + "held")
	saved.Members = []string{"a/m", "group/two"}
	if err := SaveGroup(saved); err != nil {
		t.Fatal(err)
	}
	if got := levels("held"); got != nil {
		t.Fatalf("after the group left %v", got)
	}
	if err := DeleteGroup("held"); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportGroup(text); err != nil {
		t.Fatal(err)
	}
	for _, x := range Groups() {
		if x.Name == "Held" && x.GroupEffort("group/inner") != "high" {
			t.Fatalf("imported %v", x.GroupEfforts)
		}
	}
}
