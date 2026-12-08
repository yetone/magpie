package catalog

import (
	"slices"
	"testing"
)

// NamedOwned names the list where it lies, as Named does a copy: the same
// names, and Named leaves its caller's list as it was.
func TestNamedOwnedAsNamed(t *testing.T) {
	live, known := relayLists(40)
	// two ids whose name would be the same fall back to their own
	live = append(live, Model{ID: "dup-a", Name: "Same"}, Model{ID: "dup-b", Name: "dup-b"})
	reserved := []Model{{ID: "r", Name: "Model 3"}}
	in := Decorate(live, known)
	kept := slices.Clone(in)
	want := Named(in, reserved...)
	if !slices.EqualFunc(in, kept, func(a, b Model) bool { return a.ID == b.ID && a.Name == b.Name }) {
		t.Fatal("Named wrote into its caller's list")
	}
	got := NamedOwned(in, reserved...)
	if len(got) != len(want) || &got[0] != &in[0] {
		t.Fatal("NamedOwned did not name the list where it lies")
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Name != want[i].Name {
			t.Fatalf("%d: %s %q, Named gave %q", i, got[i].ID, got[i].Name, want[i].Name)
		}
	}
	if got[7].Name != "Model 7" || got[6].Name != "Model 6" {
		t.Fatalf("not decorated: %+v %+v", got[6], got[7])
	}
}
