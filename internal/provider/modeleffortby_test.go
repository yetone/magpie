package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// A model's decision model (GoldenLoaf12h on X) is saved from the editor's
// Save with the model's other settings, checked as a group's classifier
// is, and follows a rename of the model's provider, of the decision
// model's, of the decision model's id and of a group that decides.
func TestModelEffortBySavedAndRenamed(t *testing.T) {
	prefsHome(t)
	by := "b/sol"
	if err := SetModelPrefs("a", map[string]ModelPref{"sol": {EffortBy: &by}}); err != nil {
		t.Fatal(err)
	}
	if got := ModelEffortBy("a", "sol"); got != "b/sol" {
		t.Fatalf("saved %q", got)
	}
	if got := ModelEffortBy("b", "sol"); got != "" {
		t.Fatalf("b's sol took a's: %q", got)
	}
	bad := "z/nothing"
	if err := SetModelPrefs("a", map[string]ModelPref{"sol": {EffortBy: &bad}}); err == nil {
		t.Fatal("a decision model magpie doesn't know was saved")
	}
	// the decision model's provider renamed
	if err := Rename("b", "b2"); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().ModelEffortDeciders; got["a/sol"] != "b2/sol" {
		t.Fatalf("after b's rename: %v", got)
	}
	// the model's provider renamed
	if err := Rename("a", "a2"); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().ModelEffortDeciders; got["a2/sol"] != "b2/sol" || got["a/sol"] != "" {
		t.Fatalf("after a's rename: %v", got)
	}
	// the decision model listed by an id of the user's
	if _, _, err := SetModelID("b2/sol", "sun"); err != nil {
		t.Fatal(err)
	}
	if got := ModelEffortBy("a2", "sol"); got != "b2/sun" {
		t.Fatalf("after its id: %q", got)
	}
	// a group that decides, renamed
	if err := SaveGroup(Group{Name: "Fast", Members: []string{"b2/sun"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetModelEffortBy("a2/sol", "group/fast"); err != nil {
		t.Fatal(err)
	}
	if err := RenameGroup("fast", "quick"); err != nil {
		t.Fatal(err)
	}
	if got := ModelEffortBy("a2", "sol"); got != "group/quick" {
		t.Fatalf("after the group's rename: %q", got)
	}
	// given back to the agent
	own := ""
	if err := SetModelPrefs("a2", map[string]ModelPref{"sol": {EffortBy: &own}}); err != nil {
		t.Fatal(err)
	}
	if got := settings.Load().ModelEffortDeciders; len(got) != 0 {
		t.Fatalf("given back: %v", got)
	}
}
