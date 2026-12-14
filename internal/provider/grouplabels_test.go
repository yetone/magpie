package provider

import (
	"slices"
	"testing"
)

// #10092: an auto/<model> group magpie found and a group/<id> group of the
// user's were named alike in Codex's picker — each label ended in the same
// "· routing group" — so /model couldn't say which one a pick asked for.
// Codex tells them apart by the ref each is picked by, auto/sol and
// group/manual, said after the label (catalog.Model.Apart); every other
// agent's list keeps its label as it was.
func TestCodexApartTellsSameNamedGroupsApart(t *testing.T) {
	prefsHome(t)
	// prefsHome's two providers serve sol, so magpie found auto/sol; a
	// group of the user's own is named the same as it
	if err := SaveGroup(Group{ID: "manual", Name: "Sol", Members: []string{"a/sol"}}); err != nil {
		t.Fatal(err)
	}
	shown, _ := CatalogFor("codex")
	labels := LabelsFor("codex", shown)
	apart := CodexApart(shown, labels)
	byID := map[string]string{}
	for i, e := range shown {
		byID[e.ID] = apart[i]
	}
	// the two groups read alike without it, which is what the report saw
	if byID["auto/sol"] != "auto/sol" || byID["group/manual"] != "group/manual" {
		t.Errorf("apart: auto/sol %q, group/manual %q, want each by its own ref", byID["auto/sol"], byID["group/manual"])
	}
	// a model no other entry shares a name with is named as it was
	if byID["a/sol"] != "" {
		t.Errorf("a/sol is told apart with %q, want none", byID["a/sol"])
	}
	// the gateway's own list says it too (codexListed, CodexCatalog)
	for _, m := range CodexCatalog(shown) {
		if m.ID == "auto/sol" || m.ID == "group/manual" {
			if m.Apart != m.ID {
				t.Errorf("CodexCatalog: %s is told apart with %q, want its ref", m.ID, m.Apart)
			}
		}
	}
	// and another agent's list is left alone: its label is the name and
	// "· routing group", as before
	pi := LabelsFor("pi", shown)
	if !slices.Contains(pi, "Sol · routing group") {
		t.Errorf("pi's labels changed: %q", pi)
	}
}
