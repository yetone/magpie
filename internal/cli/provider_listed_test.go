package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// `magpie provider listed` has the editor's three choices (#2105), says the
// one in use when given none, and refuses another word with nothing saved.
func TestProviderListedThreeWays(t *testing.T) {
	groupsHome(t)
	catalog.Changed = nil // no agent's files are rewritten here
	for _, c := range []struct {
		word         string
		unlist, hide bool
		says         string
	}{
		{"ungrouped", false, true, "but for those a listed routing group has"},
		{"no", true, false, "serves only through routing groups"},
		{"ungrouped", false, true, "but for those a listed routing group has"},
		{"yes", false, false, "its models are listed"},
	} {
		for _, args := range [][]string{{"provider", "listed", "a", c.word}, {"provider", "listed", "a"}} {
			out, err := runOut(t, args...)
			if err != nil || !strings.Contains(out, c.says) {
				t.Errorf("%v: %q, %v; want %q", args, out, err, c.says)
			}
			if c.word == "yes" && strings.Contains(out, "but for") {
				t.Errorf("%v: %q", args, out)
			}
		}
		if p, err := provider.Find("a"); err != nil || p.Unlisted != c.unlist || p.HideGrouped != c.hide {
			t.Errorf("%s saved unlisted %v, hideGrouped %v, %v", c.word, p.Unlisted, p.HideGrouped, err)
		}
	}
	for _, args := range [][]string{{"a", "grouped"}, {"a", "--help-me"}, {}, {"a", "no", "x"}} {
		if _, err := runOut(t, append([]string{"provider", "listed"}, args...)...); err == nil {
			t.Errorf("%v is taken", args)
		}
	}
	if p, _ := provider.Find("a"); p.Unlisted || p.HideGrouped {
		t.Errorf("a refused word was saved: %+v", p)
	}
}

// `magpie models` lists what agents see, so a model left to its group isn't
// in it, and is again once the group is gone.
func TestModelsLeavesOutGroupedOnes(t *testing.T) {
	groupsHome(t)
	catalog.Changed = nil // no agent's files are rewritten here
	// a/m is b/vendor/m too, which magpie would find a group of
	if err := provider.SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"a/m"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runOut(t, "provider", "listed", "a", "ungrouped"); err != nil {
		t.Fatal(err)
	}
	has := func(want bool, when string) {
		t.Helper()
		for _, args := range [][]string{{"models"}, {"models", "pi"}} {
			out, err := runOut(t, args...)
			ids := strings.Fields(out)
			if err != nil || slices.Contains(ids, "a/m") != want || !slices.Contains(ids, "a/only-a") {
				t.Errorf("%s: %v has a/m: want %v, and a/only-a: %v, %v", when, args, want, ids, err)
			}
		}
	}
	has(false, "a/m in a group")
	if err := provider.DeleteGroup("g"); err != nil {
		t.Fatal(err)
	}
	has(true, "the group gone")
}
