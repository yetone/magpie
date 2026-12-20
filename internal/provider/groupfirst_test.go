package provider

import (
	"os"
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
