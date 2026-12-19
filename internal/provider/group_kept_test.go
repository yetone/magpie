package provider

import (
	"path/filepath"
	"testing"
	"time"
)

// The Providers page's polls, further apart than heldFor, find a group's
// members once while the catalog they are found in is kept (KeptGroupFinder):
// each poll found every member again, a Member over a kilobyte each. A group
// saved has them found again, and the next poll sees the save.
func TestGroupMembersKeptAcrossPolls(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	defer func(d, k time.Duration) { heldFor, keptFor = d, k }(heldFor, keptFor)
	heldFor = 0           // each poll after the last one's hold has gone
	keptFor = time.Minute // a loaded machine's pause isn't the bound
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m1", "relay/m2"}}); err != nil {
		t.Fatal(err)
	}
	// as a Providers poll: a finder of its own, held
	poll := func() []Member {
		defer Hold()()
		_, ms, ok := KeptGroupFinder()(GroupPrefix + "mix")
		if !ok {
			t.Fatal("group/mix not found")
		}
		return ms
	}
	if ms := poll(); len(ms) != 2 {
		t.Fatalf("members %v, want 2", ms)
	}
	before := groupsFound.Load()
	for range 20 {
		if ms := poll(); len(ms) != 2 || ms[0].Model != "m1" || ms[1].Model != "m2" {
			t.Fatalf("members %+v, want m1 and m2", ms)
		}
	}
	if n := groupsFound.Load() - before; n != 0 {
		t.Fatalf("20 polls with nothing changed found the group's members %d times, want 0", n)
	}

	// a group saved: the next poll sees it
	if err := SaveGroup(Group{ID: "mix", Name: "mix", Members: []string{"relay/m2"}}); err != nil {
		t.Fatal(err)
	}
	if ms := poll(); len(ms) != 1 || ms[0].Model != "m2" {
		t.Fatalf("after the save: members %+v, want m2 alone", ms)
	}

	// outside a hold nothing is kept: found each time
	before = groupsFound.Load()
	for range 3 {
		if _, ms, ok := KeptGroupFinder()(GroupPrefix + "mix"); !ok || len(ms) != 1 {
			t.Fatalf("unheld: %v %v", ms, ok)
		}
	}
	if n := groupsFound.Load() - before; n != 3 {
		t.Fatalf("unheld finds counted %d, want 3", n)
	}
}
