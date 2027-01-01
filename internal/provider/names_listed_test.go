package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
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

// The Providers page asks NamesListed each poll, and counted every model
// of the catalog again each time, ~6% of what the page allocated. While a
// request holds the catalog the count is kept with it, and a group saved
// since is counted.
func TestNamesListedKeptInAHold(t *testing.T) {
	prefsHome(t)
	release := Hold()
	defer release()
	if got, want := NamesListed("")["sol"], (NameCount{Models: 2, Groups: 1}); got != want {
		t.Fatalf("names listed: %+v, want %+v", got, want)
	}
	if !raceOn {
		if n := testenv.AllocsPerRun(20, func() { NamesListed("") }); n > 2 {
			t.Errorf("names listed again in a hold allocate %.0f times, want them kept", n)
		}
	}
	if err := SaveGroup(Group{ID: "auto-sol", Name: "Sol", Members: []string{"a/sol", "b/sol"}, Unlists: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := NamesListed("")["sol"], (NameCount{Groups: 1}); got != want {
		t.Fatalf("names listed after a group was saved: %+v, want %+v", got, want)
	}
}
