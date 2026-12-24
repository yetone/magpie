package provider

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// Which edits of a group put another ahead of a member, so that the
// conversation it answers is routed anew at its next turn (BehindAt), and
// which leave it, and the prompt cache it would pay for again, alone.
func TestBehindAt(t *testing.T) {
	then, now := time.Unix(1000, 0), time.Unix(2000, 0)
	for _, c := range []struct {
		name       string
		was, g     Group
		now, still string // the members stamped now, and those whose time stays
	}{
		{"another moved ahead", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"b/x", "a/x"}}, "a/x", ""},
		{"moved to the front of all", Group{Members: []string{"a/x", "b/x", "c/x"}}, Group{Members: []string{"b/x", "a/x", "c/x"}}, "a/x c/x", ""},
		{"swapped behind the first", Group{Members: []string{"a/x", "b/x", "c/x"}}, Group{Members: []string{"a/x", "c/x", "b/x"}}, "b/x", ""},
		{"added first", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"c/x", "a/x", "b/x"}}, "a/x b/x", ""},
		{"added between", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"a/x", "c/x", "b/x"}}, "b/x", ""},
		{"added last", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"a/x", "b/x", "c/x"}}, "", ""},
		{"one ahead taken out", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"b/x"}}, "", ""},
		{"one ahead replaced", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"c/x", "b/x"}}, "b/x", ""},
		{"one ahead at another effort", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"a/x:high", "b/x"}}, "", ""},
		{"its own effort", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"a/x", "b/x:high"}}, "", ""},
		{"one ahead on another account", Group{Members: []string{"a/x#one", "b/x"}}, Group{Members: []string{"a/x#two", "b/x"}}, "b/x", ""},
		{"one ahead switched on", Group{Members: []string{"a/x", "b/x"}, Off: []string{"a/x"}}, Group{Members: []string{"a/x", "b/x"}}, "b/x", ""},
		{"one ahead switched off", Group{Members: []string{"a/x", "b/x"}}, Group{Members: []string{"a/x", "b/x"}, Off: []string{"a/x"}}, "", ""},
		{"named otherwise", Group{Name: "A", Members: []string{"a/x", "b/x"}}, Group{Name: "B", Note: "n", Members: []string{"a/x", "b/x"}}, "", ""},
		{"a time kept", Group{Members: []string{"a/x", "b/x"}, BehindAt: map[string]time.Time{"b/x": then}}, Group{Members: []string{"a/x", "b/x:low", "c/x"}}, "", "b/x:low"},
		{"a time gone with its member", Group{Members: []string{"a/x", "b/x"}, BehindAt: map[string]time.Time{"b/x": then}}, Group{Members: []string{"a/x"}}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			entries := []Entry{{ID: "a/x"}, {ID: "b/x"}, {ID: "c/x"}}
			var stamped, kept []string
			for m, at := range behindAt(entries, c.was, c.g, now) {
				if at.Equal(now) {
					stamped = append(stamped, m)
				} else if at.Equal(then) {
					kept = append(kept, m)
				}
			}
			slices.Sort(stamped)
			if got, still := strings.Join(stamped, " "), strings.Join(kept, " "); got != c.now || still != c.still {
				t.Fatalf("stamped %q, kept %q; want %q and %q", got, still, c.now, c.still)
			}
		})
	}
}

// The stamps belong to this computer's group: they follow a rename of a
// provider, stay through a sync of the group as it is, count an order
// that came with one, and go with no text shared, no version kept and no
// group made of either.
func TestBehindAtStaysHere(t *testing.T) {
	isolate(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := Save(Provider{ID: id, Name: id, Key: "k" + id, Chat: "https://" + id + ".test/v1", Models: []string{"x"}}); err != nil {
			t.Fatal(err)
		}
	}
	stored := func(id string) Group {
		t.Helper()
		gs, err := StoredGroups()
		if err != nil {
			t.Fatal(err)
		}
		g, ok := groupOf(gs, id)
		if !ok {
			t.Fatalf("no group %s", id)
		}
		return g
	}
	save := func(ms ...string) {
		t.Helper()
		if err := SaveGroup(Group{ID: "one", Name: "One", Members: ms, BehindAt: map[string]time.Time{"a/x": time.Now().Add(time.Hour)}}); err != nil {
			t.Fatal(err)
		}
	}
	save("a/x", "b/x")
	if at := stored("one").BehindAt; at != nil {
		t.Fatalf("a new group's %v", at)
	}
	save("b/x", "a/x")
	was := stored("one").BehindAt
	if at := was["a/x"]; len(was) != 1 || time.Since(at) > time.Minute || time.Since(at) < 0 {
		t.Fatalf("reordered: %v", was)
	}

	s, err := ShareGroup("one")
	if err != nil {
		t.Fatal(err)
	}
	vs, err := GroupHistory("one")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(vs)
	if strings.Contains(s, "behindAt") || strings.Contains(string(b), "behindAt") {
		t.Fatalf("the stamps went into a share or a version:\n%s\n%s", s, b)
	}

	ps, err := Stored()
	if err != nil {
		t.Fatal(err)
	}
	theirs := map[string]time.Time{"b/x": time.Now().Add(time.Hour)}
	if err := Mirror(ps, []Group{
		{ID: "one", Name: "One", Note: "synced", Members: []string{"b/x", "a/x"}, BehindAt: theirs},
		{ID: "two", Name: "Two", Members: []string{"a/x", "b/x"}, BehindAt: theirs},
	}); err != nil {
		t.Fatal(err)
	}
	if g := stored("one"); g.Note != "synced" || !maps.EqualFunc(g.BehindAt, was, time.Time.Equal) {
		t.Fatalf("synced: %v, was %v", g.BehindAt, was)
	}
	if g := stored("two"); g.BehindAt != nil {
		t.Fatalf("another computer's stamps came in: %v", g.BehindAt)
	}

	if err := Rename("a", "z"); err != nil {
		t.Fatal(err)
	}
	if g := stored("one"); len(g.BehindAt) != 1 || !g.BehindAt["z/x"].Equal(was["a/x"]) {
		t.Fatalf("renamed: %v, was %v", g.BehindAt, was)
	}

	// restored in another order, the member put behind is stamped anew
	if err := RestoreGroups([]Group{{ID: "one", Name: "One", Members: []string{"z/x", "b/x"}}}); err != nil {
		t.Fatal(err)
	}
	if g := stored("one"); g.BehindAt["b/x"].IsZero() {
		t.Fatalf("restored: %v", g.BehindAt)
	}
}
