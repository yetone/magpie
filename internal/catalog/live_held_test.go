package catalog

import (
	"fmt"
	"path/filepath"
	"testing"
)

// A list read is held once: a model looked up by its id is the list's
// own, not a third copy of every chat model beside the list and its chat
// models, and the lists are held at their length, not at the room
// json.Unmarshal's doubling left them.
func TestLiveHeldOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, draws := range []bool{false, true} {
		var ms []Model
		for i := range 300 {
			ms = append(ms, Model{ID: fmt.Sprintf("m%d", i), Name: "Model", Draws: draws && i%7 == 0})
		}
		if err := SaveLive("acct", "https://a/v1", ms); err != nil {
			t.Fatal(err)
		}
		chat, _, ok := LiveShared("acct")
		all, _ := LiveAll("acct")
		if !ok || len(all) != 300 {
			t.Fatalf("draws %v: read %d models", draws, len(all))
		}
		if cap(all) != len(all) {
			t.Errorf("draws %v: the list is held with room for %d models, %d in it", draws, cap(all), len(all))
		}
		if cap(chat) != len(chat) {
			t.Errorf("draws %v: the chat models are held with room for %d, %d in them", draws, cap(chat), len(chat))
		}
		for i := range chat {
			got := LiveByIDShared("acct", chat[i].ID)
			if len(got) != 1 || &got[0] != &chat[i] {
				t.Fatalf("draws %v: %s looked up by id is a copy of the list's, not the list's own", draws, chat[i].ID)
			}
		}
		// what a caller adds to a looked-up model's list is its own
		got := LiveByIDShared("acct", chat[0].ID)
		_ = append(got, Model{ID: "added"})
		if chat[1].ID == "added" {
			t.Fatalf("draws %v: an append to one id's models wrote into the list", draws)
		}
	}
}
