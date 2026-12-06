package provider

import (
	"os"
	"slices"
	"testing"
)

func historySandbox(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Provider{ID: "a", Name: "a", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y", "z"}}); err != nil {
		t.Fatal(err)
	}
}

func kinds(t *testing.T, id string) []string {
	t.Helper()
	vs, err := GroupHistory(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, v := range vs {
		out = append(out, v.Kind)
	}
	return out
}

func TestGroupHistoryKeepsEachVersion(t *testing.T) {
	historySandbox(t)
	if err := SaveGroup(Group{ID: "top", Name: "Top", Members: []string{"a/x", "a/y"}, Routing: Manual, Pick: "a/x"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "top", Name: "Top", Members: []string{"a/y", "a/z"}, Routing: Manual, Pick: "a/y"}); err != nil {
		t.Fatal(err)
	}
	// its state, not what it is: no version
	if err := SwitchGroup("top", false); err != nil {
		t.Fatal(err)
	}
	if err := PickGroup("top", "a/z"); err != nil {
		t.Fatal(err)
	}
	// a save of a provider changes no group
	if err := Save(Provider{ID: "b", Name: "b", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"w"}}); err != nil {
		t.Fatal(err)
	}
	if got := kinds(t, "top"); !slices.Equal(got, []string{"created", "changed"}) {
		t.Fatalf("versions %v", got)
	}
	if err := RestoreGroup("top", 1); err != nil {
		t.Fatal(err)
	}
	vs, _ := GroupHistory("top")
	last := vs[len(vs)-1]
	if last.Kind != "restored" || last.From != 1 || last.V != 3 {
		t.Fatalf("restore recorded %+v", last)
	}
	var g Group
	for _, x := range load().Groups {
		if x.ID == "top" {
			g = x
		}
	}
	if !slices.Equal(g.Members, []string{"a/x", "a/y"}) {
		t.Fatalf("restored members %v", g.Members)
	}
	// switched off before, it stays off; a/z is gone, so the pick is the
	// version's
	if !g.Disabled || g.Pick != "a/x" {
		t.Fatalf("restore changed its state: disabled %v pick %q", g.Disabled, g.Pick)
	}
	// going back is undone as any change is
	if err := RestoreGroup("top", 2); err != nil {
		t.Fatal(err)
	}
	if got := kinds(t, "top"); !slices.Equal(got, []string{"created", "changed", "restored", "restored"}) {
		t.Fatalf("versions %v", got)
	}
	if err := RestoreGroup("top", 9); err == nil {
		t.Fatal("restored a version it doesn't have")
	}
}

// A group saved before magpie kept history keeps the version it was
// before its first change.
func TestGroupHistoryKeepsTheVersionBefore(t *testing.T) {
	historySandbox(t)
	if err := SaveGroup(Group{ID: "old", Name: "Old", Members: []string{"a/x"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(historyPath()); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "old", Name: "Old", Members: []string{"a/y"}}); err != nil {
		t.Fatal(err)
	}
	vs, _ := GroupHistory("old")
	if len(vs) != 2 || vs[0].Kind != "before" || !slices.Equal(vs[0].Group.Members, []string{"a/x"}) || vs[1].Kind != "changed" {
		t.Fatalf("versions %+v", vs)
	}
}

func TestGroupHistoryFollowsARename(t *testing.T) {
	historySandbox(t)
	if err := SaveGroup(Group{ID: "one", Name: "One", Members: []string{"a/x"}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "one", Name: "One", Members: []string{"a/x", "a/y"}}); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("one", "two"); err != nil {
		t.Fatal(err)
	}
	if got := kinds(t, "two"); !slices.Equal(got, []string{"created", "changed", "renamed"}) {
		t.Fatalf("versions %v", got)
	}
	if got := kinds(t, "one"); len(got) != 0 {
		t.Fatalf("the old id kept %v", got)
	}
	if err := RestoreGroup("two", 1); err != nil {
		t.Fatal(err)
	}
	g, _, ok := FindGroup("group/two")
	if !ok || !slices.Equal(g.Members, []string{"a/x"}) {
		t.Fatalf("%v %v", ok, g.Members)
	}
}

func TestGroupHistoryKeepsARemovedGroup(t *testing.T) {
	historySandbox(t)
	if err := SaveGroup(Group{ID: "gone", Name: "Gone", Members: []string{"a/x"}}); err != nil {
		t.Fatal(err)
	}
	if err := DeleteGroup("gone"); err != nil {
		t.Fatal(err)
	}
	vs, _ := GroupHistory("gone")
	if len(vs) != 2 || vs[1].Kind != "removed" || !slices.Equal(vs[1].Group.Members, []string{"a/x"}) {
		t.Fatalf("versions %+v", vs)
	}
	// and it comes back from its history
	if err := RestoreGroup("gone", 1); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := FindGroup("group/gone"); !ok {
		t.Fatal("not restored")
	}
}

func TestGroupHistoryIsBounded(t *testing.T) {
	historySandbox(t)
	for i := range historyKept + 5 {
		ms := []string{"a/x"}
		if i%2 == 1 {
			ms = []string{"a/y"}
		}
		if err := SaveGroup(Group{ID: "busy", Name: "Busy", Members: ms}); err != nil {
			t.Fatal(err)
		}
	}
	vs, _ := GroupHistory("busy")
	if len(vs) != historyKept || vs[len(vs)-1].V != historyKept+5 {
		t.Fatalf("%d versions, last v%d", len(vs), vs[len(vs)-1].V)
	}
}

// A history that can't be read is left as it is, and the save still
// goes through: the group is the user's, the history a help.
func TestUnreadableGroupHistoryLeftAlone(t *testing.T) {
	historySandbox(t)
	if err := SaveGroup(Group{ID: "g", Name: "G", Members: []string{"a/x"}}); err != nil {
		t.Fatal(err)
	}
	bad := []byte("{not json")
	if err := os.WriteFile(historyPath(), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "g", Name: "G", Members: []string{"a/y"}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(historyPath()); string(b) != string(bad) {
		t.Fatalf("written over: %s", b)
	}
	if _, err := GroupHistory("g"); err == nil {
		t.Fatal("an unreadable history read as empty")
	}
}

// A version is restored whole: what it left unset (masking following
// Settings, no gateway keys, its members in their own order) is unset
// again, not kept from the version restored over (ManTouMT, #9101).
// SaveGroup reads "" and nil as a caller that doesn't know of them.
func TestRestoreGroupClearsWhatTheVersionLeftUnset(t *testing.T) {
	historySandbox(t)
	if err := SaveGroup(Group{ID: "mask", Name: "Mask", Members: []string{"a/x"}, Match: []string{"a/*"}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "mask", Name: "Mask", Members: []string{"a/x"}, Match: []string{"a/*"},
		Redact: RedactOn, Keys: []string{"gw-key-1"}, Placed: []string{"a/z", "a/x", "a/y"}}); err != nil {
		t.Fatal(err)
	}
	stored := func() Group {
		t.Helper()
		gs, err := StoredGroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range gs {
			if g.ID == "mask" {
				return g
			}
		}
		t.Fatal("mask is gone")
		return Group{}
	}
	if g := stored(); g.Redact != RedactOn || !slices.Equal(g.Keys, []string{"gw-key-1"}) || len(g.Placed) == 0 {
		t.Fatalf("v2 saved as %q %v %v", g.Redact, g.Keys, g.Placed)
	}
	if err := RestoreGroup("mask", 1); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.Redact != "" || g.Keys != nil || g.Placed != nil {
		t.Fatalf("v1 restored with v2's redact %q, keys %v, placed %v", g.Redact, g.Keys, g.Placed)
	}
	// and v2's are restored as they were
	if err := RestoreGroup("mask", 2); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.Redact != RedactOn || !slices.Equal(g.Keys, []string{"gw-key-1"}) || !slices.Equal(g.Placed, []string{"a/z", "a/x", "a/y"}) {
		t.Fatalf("v2 restored as %q %v %v", g.Redact, g.Keys, g.Placed)
	}
	// an ordinary save that doesn't know of them still leaves them be
	if err := SaveGroup(Group{ID: "mask", Name: "Mask 2", Members: []string{"a/x"}, Match: []string{"a/*"}}); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.Redact != RedactOn || !slices.Equal(g.Keys, []string{"gw-key-1"}) || len(g.Placed) == 0 {
		t.Fatalf("a save that sent none of them changed them: %q %v %v", g.Redact, g.Keys, g.Placed)
	}
}
