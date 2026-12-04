package provider

import (
	"slices"
	"testing"
)

// An X user turned "Names in agents’ lists" off on Routing, whose group
// editor then said "GPT 6.1 Sol", while the agents' lists still said "GPT
// 6.1 Sol · routing group". The lists were right: a group magpie found is
// named as its model, which the providers' models are listed by too, so
// the suffix tells them apart (LabelsFor). NamesListed counts what the
// editors need to say so, and keeping the group's models out of the lists
// (Unlists) drops it.
func TestNamesListedFoundGroupKeepsItsSuffix(t *testing.T) {
	prefsHome(t)
	if err := SetSuffixMode(SuffixOff); err != nil {
		t.Fatal(err)
	}
	labels := func() []string {
		shown, _ := CatalogFor("opencode")
		out := Labels(shown)
		slices.Sort(out)
		return out
	}
	if got, want := labels(), []string{"Sol · A", "Sol · B", "Sol · routing group"}; !slices.Equal(got, want) {
		t.Fatalf("off, a found group of a listed model: %q, want %q", got, want)
	}
	if got, want := NamesListed("")["sol"], (NameCount{Models: 2, Groups: 1}); got != want {
		t.Fatalf("names listed: %+v, want %+v", got, want)
	}
	// its models kept out of the lists: the group's name stands alone
	if err := SaveGroup(Group{ID: "auto-sol", Name: "Sol", Members: []string{"a/sol", "b/sol"}, Unlists: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := labels(), []string{"Sol"}; !slices.Equal(got, want) {
		t.Fatalf("off, the group alone: %q, want %q", got, want)
	}
	if got, want := NamesListed("")["sol"], (NameCount{Groups: 1}); got != want {
		t.Fatalf("names listed, the group alone: %+v, want %+v", got, want)
	}
}
