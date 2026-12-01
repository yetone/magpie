package provider

import "testing"

// A group's reviewer is one of its members, as the member is spelled: kept
// through a save, out when it leaves the group or nobody is left for it to
// review, and with its provider when that is renamed or removed.
func TestGroupReviewIsAMember(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"x"}}); err != nil {
			t.Fatal(err)
		}
	}
	review := func(g Group) string {
		t.Helper()
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
		got, _, ok := FindGroup(GroupPrefix + g.ID)
		if !ok {
			t.Fatalf("no group %s", g.ID)
		}
		return got.Review
	}
	if got := review(Group{ID: "w", Name: "W", Members: []string{"a/x", "b/x"}, Review: " magpie/b/x "}); got != "b/x" {
		t.Fatalf("saved as %q", got)
	}
	if got := review(Group{ID: "w", Name: "W", Members: []string{"a/x", "b/x"}, Review: "c/x"}); got != "" {
		t.Fatalf("not a member, kept as %q", got)
	}
	if got := review(Group{ID: "w", Name: "W", Members: []string{"b/x"}, Review: "b/x"}); got != "" {
		t.Fatalf("alone, kept as %q", got)
	}
	review(Group{ID: "w", Name: "W", Members: []string{"a/x", "b/x"}, Review: "b/x"})
	if err := Rename("b", "bb"); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := FindGroup(GroupPrefix + "w"); g.Review != "bb/x" {
		t.Fatalf("renamed: %q in %v", g.Review, g.Members)
	}
	g := withoutRemoved(Group{Members: []string{"a/x", "bb/x", "c/x"}, Review: "bb/x"}, map[string]bool{"a": true, "c": true})
	if g.Review != "" {
		t.Fatalf("its provider removed: %q", g.Review)
	}
	g = withoutRemoved(Group{Members: []string{"a/x", "bb/x", "c/x"}, Review: "a/x"}, map[string]bool{"a": true})
	if g.Review != "" {
		t.Fatalf("nobody left to review: %q in %v", g.Review, g.Members)
	}
	g = withoutRemoved(Group{Members: []string{"a/x", "bb/x", "c/x"}, Review: "a/x"}, map[string]bool{"a": true, "bb": true})
	if g.Review != "a/x" {
		t.Fatalf("another removed: %q", g.Review)
	}
}
