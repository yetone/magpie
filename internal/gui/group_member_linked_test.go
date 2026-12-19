package gui

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// cheez_ai on X: a group magpie found, in a group of the user's, stays
// linked to its model when the found group's id is gone (here: one
// provider left, groups of one off). The gateway still sends to it
// (provider's TestGroupInAGroupDownToOneProvider), and the group's editor
// says it is ready with its one model, not a dead id.
func TestGroupEditorShowsALinkedFoundGroup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	save := func(id string, models ...string) {
		t.Helper()
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
			t.Fatal(err)
		}
	}
	save("a", "solo-9")
	save("b", "solo-9")
	save("c", "plain")
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"group/auto-solo-9", "c/plain"}}); err != nil {
		t.Fatal(err)
	}
	save("b", "x")
	var mine groupJSON
	for _, g := range groupsState().Groups {
		if g.ID == "mine" {
			mine = g
		}
	}
	for _, m := range mine.Info {
		if m.ID != "group/auto-solo-9" {
			continue
		}
		if !m.Group || !m.Ready || m.On != 1 || m.Name == "auto-solo-9" {
			t.Errorf("the found group linked in Mine reads %+v", m)
		}
		return
	}
	t.Fatalf("Mine has no group/auto-solo-9: %+v", mine.Info)
}
