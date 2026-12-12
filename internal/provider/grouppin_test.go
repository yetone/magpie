package provider

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// A group pinned on the Routing page (an X user: the groups magpie found
// and their own were mixed, and none could be pinned) is held at the top
// of that page's list and nowhere else: Groups, the gateway's model list
// and the groups a request falls back to keep the order the user
// arranged. Pinning is no new version, a save keeps it, a copy or a
// share doesn't carry it, and a group magpie found can't be pinned until
// changing it makes it the user's. A providers.json from before pinning
// loads and writes back as it was.
func TestPinGroup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(strings.TrimSuffix(Path(), "providers.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	// as a magpie before pinning wrote it: two providers serving x (so
	// magpie finds auto-x), three groups of the user's, arranged
	old := `{
  "providers": [
    {"id": "a", "name": "A", "key": "k", "chat": "http://127.0.0.1:1/v1", "models": ["x", "y"]},
    {"id": "b", "name": "B", "key": "k", "chat": "http://127.0.0.1:1/v1", "models": ["x"]}
  ],
  "groups": [
    {"id": "one", "name": "One", "members": ["a/x"]},
    {"id": "two", "name": "Two", "members": ["b/x", "a/y"], "routing": "ordered"},
    {"id": "three", "name": "Three", "members": ["a/x", "b/x"], "disabled": true}
  ],
  "groupOrder": ["two", "one", "three"]
}
`
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	var was struct {
		Groups []Group `json:"groups"`
	}
	if err := json.Unmarshal([]byte(old), &was); err != nil {
		t.Fatal(err)
	}
	stored := func() []Group {
		t.Helper()
		gs, err := StoredGroups()
		if err != nil {
			t.Fatal(err)
		}
		return gs
	}
	same := func(a, b []Group) bool {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return string(x) == string(y)
	}
	if gs := stored(); !same(gs, was.Groups) {
		t.Fatalf("an old file's groups read as\n%+v\nnot\n%+v", gs, was.Groups)
	}
	ids := func() []string {
		var out []string
		for _, g := range Groups() {
			if g.Pinned && !g.Hidden {
				out = append(out, "^"+g.ID)
			} else if !g.Hidden {
				out = append(out, g.ID)
			}
		}
		return out
	}
	listed := func() []string {
		var out []string
		for _, e := range Catalog() {
			if strings.HasPrefix(e.ID, GroupPrefix) {
				out = append(out, e.ID)
			}
		}
		return out
	}
	order, catalog := ids(), listed()
	if !slices.Equal(order, []string{"two", "one", "three", "auto-x"}) {
		t.Fatalf("the old file's groups: %v", order)
	}
	fallback := slices.Clone(MemberGroups()["a/x"])
	if len(fallback) < 2 {
		t.Fatalf("a/x is in %v", fallback)
	}
	history := func(id string) int {
		t.Helper()
		vs, err := GroupHistory(id)
		if err != nil {
			t.Fatal(err)
		}
		return len(vs)
	}
	versions := history("one")

	if err := PinGroup("one", true); err != nil {
		t.Fatal(err)
	}
	if err := PinGroup("three", true); err != nil {
		t.Fatal(err) // switched off, still the user's to pin
	}
	if got := ids(); !slices.Equal(got, []string{"two", "^one", "^three", "auto-x"}) {
		t.Fatalf("pinned, Groups moved: %v", got)
	}
	if got := listed(); !slices.Equal(got, catalog) {
		t.Fatalf("pinned, the gateway's model list moved:\n%v\nnot\n%v", got, catalog)
	}
	if got := MemberGroups()["a/x"]; !slices.Equal(got, fallback) {
		t.Fatalf("pinned, a/x falls back to %v, not %v", got, fallback)
	}
	if n := history("one"); n != versions {
		t.Fatalf("pinning made a version: %d, was %d", n, versions)
	}

	// a save keeps it pinned; a copy and a share don't carry it
	g, _, ok := FindGroup("group/one")
	if !ok {
		t.Fatal("no group one")
	}
	g.Note = "mine"
	g.Pinned = false // what the page sends doesn't decide it
	if err := SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Contains(got, "^one") {
		t.Fatalf("saved, one is no longer pinned: %v", got)
	}
	c, err := CopyGroup("one", "One copy")
	if err != nil {
		t.Fatal(err)
	}
	if c.Pinned || slices.Contains(ids(), "^"+c.ID) {
		t.Fatalf("its copy is pinned: %v", ids())
	}
	if text, err := ShareGroup("one"); err != nil || strings.Contains(text, "pinned") {
		t.Fatalf("shared as %q (%v)", text, err)
	}

	// one magpie found is the catalog's: it says how to make it yours
	if err := PinGroup("auto-x", true); err == nil || !strings.Contains(err.Error(), "found by magpie") {
		t.Fatalf("a found group pinned: %v", err)
	}
	if err := PinGroup("nope", true); err == nil {
		t.Fatal("a group that isn't there pinned")
	}

	// let go, the file has what it had before pinning, no pinned key left
	for _, id := range []string{"one", "three"} {
		if err := PinGroup(id, false); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"pinned"`) {
		t.Fatalf("unpinned, the file still says pinned:\n%s", raw)
	}
	if got := ids(); !slices.Equal(got, []string{"two", "one", c.ID, "three", "auto-x"}) {
		t.Fatalf("unpinned: %v", got)
	}
}
