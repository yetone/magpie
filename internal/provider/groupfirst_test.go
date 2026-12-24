package provider

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// An account put first in a group on the Routing page (xiaoyumuxi on
// Discord) is kept in providers.json with the group, so it is first again
// after a restart; a save from the editor keeps it, it is no new version,
// a copy and a share don't carry it, setting or clearing it routes the
// group's conversations anew (RoutedAt), and "" lets the group's order go
// first again, leaving no first key in the file. A group magpie found and
// a value that names no account are refused.
func TestFirstInGroup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(strings.TrimSuffix(Path(), "providers.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{
  "providers": [
    {"id": "a", "name": "A", "key": "k", "chat": "http://127.0.0.1:1/v1", "models": ["x", "y"]},
    {"id": "b", "name": "B", "key": "k", "chat": "http://127.0.0.1:1/v1", "models": ["x", "y"]}
  ],
  "groups": [
    {"id": "one", "name": "One", "members": ["a/x", "b/x"], "routing": "ordered", "routedAt": "2026-01-01T00:00:00Z"}
  ]
}
`
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	stored := func() Group {
		t.Helper()
		gs, err := StoredGroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range gs {
			if g.ID == "one" {
				return g
			}
		}
		t.Fatal("no group one")
		return Group{}
	}
	history := func() int {
		t.Helper()
		vs, err := GroupHistory("one")
		if err != nil {
			t.Fatal(err)
		}
		return len(vs)
	}
	versions, routedWas := history(), stored().RoutedAt

	acct := "b/" + KeyID("k")
	if err := FirstInGroup("one", acct); err != nil {
		t.Fatal(err)
	}
	g := stored()
	if g.First != acct {
		t.Fatalf("first is %q, want %q", g.First, acct)
	}
	if !g.RoutedAt.After(routedWas) || time.Since(g.RoutedAt) > time.Minute {
		t.Fatalf("routed at %v, was %v", g.RoutedAt, routedWas)
	}
	if n := history(); n != versions {
		t.Fatalf("putting an account first made a version: %d, was %d", n, versions)
	}

	// the editor's save keeps it, whatever it sends
	e, _, ok := FindGroup("group/one")
	if !ok {
		t.Fatal("no group one")
	}
	e.Note, e.First = "mine", ""
	if err := SaveGroup(e); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.First != acct || g.Note != "mine" {
		t.Fatalf("saved: first %q, note %q", g.First, g.Note)
	}
	c, err := CopyGroup("one", "One copy")
	if err != nil {
		t.Fatal(err)
	}
	if c.First != "" {
		t.Fatalf("its copy has %q first", c.First)
	}
	if text, err := ShareGroup("one"); err != nil || strings.Contains(text, acct) || strings.Contains(text, `"first"`) {
		t.Fatalf("shared as %q (%v)", text, err)
	}

	// parent fold group pin (chen on Discord): mutually exclusive with account
	// pin in Group.First, keeps effort suffix, survives SaveGroup, dropped by
	// copy/share, and makes no history version
	versions = history()
	mem := FirstMemberPrefix + "b/x"
	if err := FirstInGroup("one", mem); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.First != mem {
		t.Fatalf("member first is %q, want %q", g.First, mem)
	}
	if p, m, ef, ok := FirstMember("MEMBER:b/x:HIGH"); !ok || p != "b" || m != "x" || ef != "high" {
		t.Fatalf("FirstMember(MEMBER:b/x:HIGH) = %q %q %q %v", p, m, ef, ok)
	}
	if p, m, ef, ok := FirstMember("member:openrouter/deepseek/r1:free"); !ok || p != "openrouter" || m != "deepseek/r1:free" || ef != "" {
		t.Fatalf("FirstMember(:free) = %q %q %q %v", p, m, ef, ok)
	}
	if err := FirstInGroup("one", "MEMBER:b/x:HIGH"); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.First != FirstMemberPrefix+"b/x:high" {
		t.Fatalf("canonical member first is %q", g.First)
	}
	if n := history(); n != versions {
		t.Fatalf("putting a member group first made a version: %d, was %d", n, versions)
	}
	// switching back to an account pin replaces the member group pin
	if err := FirstInGroup("one", acct); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.First != acct {
		t.Fatalf("switched back to account: first %q, want %q", g.First, acct)
	}

	for _, bad := range []string{"b", "/" + KeyID("k"), "b/ ", "member:", "member:b", "member:/x", "member:b/ "} {
		if err := FirstInGroup("one", bad); err == nil {
			t.Fatalf("%q put first", bad)
		}
	}
	if err := FirstInGroup("auto-y", acct); err == nil || !strings.Contains(err.Error(), "found by magpie") {
		t.Fatalf("an account put first in a found group: %v", err)
	}
	if err := FirstInGroup("nope", acct); err == nil {
		t.Fatal("an account put first in a group that isn't there")
	}
	if g := stored(); g.First != acct {
		t.Fatalf("a refused one changed first to %q", g.First)
	}

	if err := FirstInGroup("one", ""); err != nil {
		t.Fatal(err)
	}
	if g := stored(); g.First != "" || g.RoutedAt.Before(routedWas.Add(time.Hour)) {
		t.Fatalf("let go: first %q, routed at %v", g.First, g.RoutedAt)
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"first"`) {
		t.Fatalf("let go, the file still says first:\n%s", raw)
	}
}

// Mirror (sync pull) keeps this computer's manual stage pin (account or folded
// parent member) and never imports another computer's pin; RestoreGroups keeps
// the local pin when the backup carries none, and restores an explicit pin.
func TestFirstInGroupKeptAcrossMirrorAndRestore(t *testing.T) {
	isolate(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, p := range []Provider{
		{ID: "a", Name: "A", Key: "ka", Chat: "https://a.test/v1", Models: []string{"x"}},
		{ID: "b", Name: "B", Key: "kb", Chat: "https://b.test/v1", Models: []string{"x"}},
	} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveGroup(Group{Name: "One", Members: []string{"a/x", "b/x"}, Routing: Ordered}); err != nil {
		t.Fatal(err)
	}
	acct := "b/" + KeyID("kb")
	if err := FirstInGroup("one", acct); err != nil {
		t.Fatal(err)
	}
	ps, err := Stored()
	if err != nil {
		t.Fatal(err)
	}
	routedBefore := GroupRoutedAt("one")

	// Mirror with remote group (different note, empty First) and a new remote group carrying another computer's pin
	if err := Mirror(ps, []Group{
		{ID: "one", Name: "One", Note: "synced", Members: []string{"a/x", "b/x"}, Routing: Ordered},
		{ID: "two", Name: "Two", Members: []string{"a/x"}, Routing: Ordered, First: "a/" + KeyID("ka")},
	}); err != nil {
		t.Fatal(err)
	}
	gs, err := StoredGroups()
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].First != acct || gs[0].Note != "synced" || !gs[0].RoutedAt.Equal(routedBefore) {
		t.Fatalf("after Mirror: one = %+v (want First=%q, Note=synced)", gs[0], acct)
	}
	if gs[1].First != "" || !gs[1].RoutedAt.IsZero() {
		t.Fatalf("new synced group imported remote pin: %+v", gs[1])
	}

	// Switch to folded parent-member pin, then Mirror with another computer's pin and changed routing
	mem := FirstMemberPrefix + "b/x"
	if err := FirstInGroup("one", mem); err != nil {
		t.Fatal(err)
	}
	if err := Mirror(ps, []Group{
		{ID: "one", Name: "One", Members: []string{"a/x", "b/x"}, Routing: Cheapest, First: "a/" + KeyID("ka")},
	}); err != nil {
		t.Fatal(err)
	}
	gs, _ = StoredGroups()
	if len(gs) != 1 || gs[0].First != mem || gs[0].Routing != Cheapest {
		t.Fatalf("after Mirror with remote pin: %+v", gs)
	}

	// RestoreGroups with empty First keeps local pin; explicit First restores it
	if err := RestoreGroups([]Group{{ID: "one", Name: "One", Note: "restored", Members: []string{"a/x", "b/x"}, Routing: Cheapest}}); err != nil {
		t.Fatal(err)
	}
	gs, _ = StoredGroups()
	if len(gs) != 1 || gs[0].First != mem || gs[0].Note != "restored" {
		t.Fatalf("RestoreGroups with empty First wiped pin: %+v", gs)
	}
	if err := RestoreGroups([]Group{{ID: "one", Name: "One", Members: []string{"a/x", "b/x"}, Routing: Cheapest, First: acct}}); err != nil {
		t.Fatal(err)
	}
	gs, _ = StoredGroups()
	if len(gs) != 1 || gs[0].First != acct {
		t.Fatalf("RestoreGroups with explicit First: %+v", gs)
	}
}

// The newest thing the user did wins: a pin made on the Routing page ends
// with an edit of the group that puts another member first, and with its
// member taken out, so the order the page lists is the one requests take
// (missdeerme on X). Any other edit keeps it.
func TestPinEndsWhenAnotherIsPutFirst(t *testing.T) {
	const a, b, c = "a/x", "b/x", "c/x"
	acct := func(p string) string { return p + "/" + KeyID("k"+p) }
	group := func(ms ...string) Group {
		return Group{ID: "one", Name: "One", Members: ms, Routing: Ordered}
	}
	off := func(g Group, ms ...string) Group { g.Off = ms; return g }
	for _, tc := range []struct {
		name  string
		was   Group
		first string
		now   Group
		kept  bool
	}{
		{"another moved first", group(a, b, c), "member:a/x", group(b, a, c), false},
		{"another moved first, an account pinned", group(a, b, c), acct("a"), group(b, a, c), false},
		{"one added first", group(a, b), "member:b/x", group(c, a, b), false},
		{"the first replaced", group(a, b), acct("b"), group(c, b), false},
		{"another moved first behind one that is off", off(group(a, c, b), a), "member:c/x", off(group(a, b, c), a), false},
		{"the pinned one taken out", group(a, b, c), "member:c/x", group(a, b), false},

		{"nothing moved", group(a, b, c), "member:c/x", group(a, b, c), true},
		{"others swapped behind the first", group(a, b, c), "member:c/x", group(a, c, b), true},
		{"one added last", group(a, b), acct("b"), group(a, b, c), true},
		{"the first taken out", group(a, b, c), "member:c/x", group(b, c), true},
		{"the pinned one moved first", group(a, b, c), "member:c/x", group(c, a, b), true},
		{"its account's member moved first", group(a, b, c), acct("c"), group(c, a, b), true},
		{"the first at another effort", group(a, b), "member:b/x", group(a+":high", b), true},
		{"the first switched on", off(group(a, b, c), a), "member:c/x", group(a, b, c), true},
		{"the pinned one switched off", group(a, b, c), "member:c/x", off(group(a, b, c), c), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			for _, p := range []string{"a", "b", "c"} {
				if err := Save(Provider{ID: p, Name: strings.ToUpper(p), Key: "k" + p, Chat: "https://" + p + ".test/v1", Models: []string{"x"}}); err != nil {
					t.Fatal(err)
				}
			}
			if err := SaveGroup(tc.was); err != nil {
				t.Fatal(err)
			}
			if err := FirstInGroup("one", tc.first); err != nil {
				t.Fatal(err)
			}
			want := ""
			if tc.kept {
				want = tc.first
			}
			pinnedOn := strings.TrimPrefix(tc.first, FirstMemberPrefix)
			if !strings.HasPrefix(tc.first, FirstMemberPrefix) {
				pinnedOn = strings.SplitN(tc.first, "/", 2)[0] + "/x"
			}
			first := func() string {
				t.Helper()
				gs, err := StoredGroups()
				if err != nil || len(gs) != 1 {
					t.Fatalf("groups: %v %v", gs, err)
				}
				return gs[0].First
			}
			draft := tc.now
			draft.First = tc.first
			if got := FirstSaved("one", draft, false); got != want {
				t.Fatalf("previewed: first %q, want %q", got, want)
			}
			// a pin made after that order, in the open editor, is the newer
			newer := tc.first
			if !slices.Contains(tc.now.Members, pinnedOn) {
				newer = ""
			}
			if got := FirstSaved("one", draft, true); got != newer {
				t.Fatalf("previewed, pinned since: first %q, want %q", got, newer)
			}
			if err := SaveGroup(tc.now); err != nil {
				t.Fatal(err)
			}
			if got := first(); got != want {
				t.Fatalf("saved: first %q, want %q", got, want)
			}

			// brought by a sync or a backup it counts the same
			for how, bring := range map[string]func() error{
				"synced": func() error {
					ps, err := Stored()
					if err != nil {
						return err
					}
					return Mirror(ps, []Group{tc.now})
				},
				"restored": func() error { return RestoreGroups([]Group{tc.now}) },
			} {
				if err := SaveGroup(tc.was); err != nil {
					t.Fatal(err)
				}
				if err := FirstInGroup("one", tc.first); err != nil {
					t.Fatal(err)
				}
				if err := bring(); err != nil {
					t.Fatal(err)
				}
				if got := first(); got != want {
					t.Fatalf("%s: first %q, want %q", how, got, want)
				}
			}
		})
	}
}
