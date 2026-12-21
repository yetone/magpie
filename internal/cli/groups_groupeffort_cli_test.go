package cli

import (
	"slices"
	"strings"
	"testing"
)

// A group in the group typed at one level (tmr11235 on X) is the group
// set at it: kept beside it, shown as typed, and cleared by a models=
// that names it without one; at several levels it is refused.
func TestGroupInGroupEffortCLI(t *testing.T) {
	groupsHome(t)
	if _, err := addGroup("Inner", []string{"models=a/m"}); err != nil {
		t.Fatal(err)
	}
	g, err := addGroup("Top", []string{"models=group/inner:LOW,b/vendor/m"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Members, []string{"group/inner", "b/vendor/m"}) || g.GroupEffort("group/inner") != "low" {
		t.Fatalf("members %v levels %v", g.Members, g.GroupEfforts)
	}
	out, err := said(t, func() error { return showGroup(g) })
	if err != nil || !strings.Contains(out, "group/inner:low") {
		t.Fatalf("shown %v:\n%s", err, out)
	}
	if _, err := setGroup("top", []string{"models=group/inner:low+high"}); err == nil || !strings.Contains(err.Error(), "not among several") {
		t.Fatalf("several levels: %v", err)
	}
	if g, err = setGroup("top", []string{"models=group/inner,b/vendor/m"}); err != nil || g.GroupEfforts != nil {
		t.Fatalf("models= without one: %v %v", g.GroupEfforts, err)
	}
}
