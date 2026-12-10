package provider

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// listedHome is a magpie with one relay serving m1 and m2, found groups
// off, and the groups glm-5.3-flash and other of the user's.
func listedHome(t *testing.T) {
	t.Helper()
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	for _, g := range []Group{{ID: "glm-5.3-flash", Name: "GLM Flash", Members: []string{"relay/m1"}}, {ID: "other", Name: "Other", Members: []string{"relay/m2"}}} {
		if err := SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
}

// listedGroup is the saved group id, as Groups reads it.
func listedGroup(t *testing.T, id string) Group {
	t.Helper()
	for _, g := range Groups() {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("no group %s", id)
	return Group{}
}

func relist(t *testing.T, id, listed string) error {
	t.Helper()
	g := listedGroup(t, id)
	g.ListedAs = listed
	return SaveGroup(g)
}

// A routing group is listed by a name of the user's own, as a model's
// "Listed as" is (煮酒 on Discord: GLM-5.3-Flash, where the id can only be
// glm-5.3-flash): the catalog names it so, a request for that name in any
// case is the group's, with an effort and Claude Code's [1m] kept, and its
// own id stays it too.
func TestGroupListedAs(t *testing.T) {
	listedHome(t)
	if _, _, ok := FindGroup("group/GLM-5.3-Flash"); ok {
		t.Fatal("found by a name it isn't listed as")
	}
	if err := relist(t, "glm-5.3-flash", " GLM-5.3-Flash "); err != nil {
		t.Fatal(err)
	}
	g := listedGroup(t, "glm-5.3-flash")
	if g.ListedAs != "GLM-5.3-Flash" || g.Ref() != "group/GLM-5.3-Flash" {
		t.Fatalf("listed as %q, ref %s", g.ListedAs, g.Ref())
	}
	shown, _ := CatalogFor("claude")
	if got := ids(shown); !slices.Contains(got, "group/GLM-5.3-Flash") || slices.Contains(got, "group/glm-5.3-flash") || !slices.Contains(got, "group/other") {
		t.Fatalf("catalog: %v", got)
	}
	for _, ref := range []string{"group/GLM-5.3-Flash", "group/glm-5.3-flash", "group/Glm-5.3-FLASH", "group/GLM-5.3-Flash[1m]", " group/GLM-5.3-Flash "} {
		found, ms, ok := FindGroup(ref)
		if !ok || found.ID != "glm-5.3-flash" || len(ms) != 1 {
			t.Errorf("FindGroup(%q): %v %s %d", ref, ok, found.ID, len(ms))
		}
	}
	for in, want := range map[string]string{
		"group/GLM-5.3-Flash":            "group/glm-5.3-flash",
		"group/gLm-5.3-flash:HIGH[1m]":   "group/glm-5.3-flash:high[1m]",
		"group/glm-5.3-flash":            "group/glm-5.3-flash",
		"group/other":                    "group/other",
		"group/Other":                    "group/Other", // listed by its id: as before
		"relay/GLM-5.3-Flash":            "relay/GLM-5.3-Flash",
		"group/GLM-5.3-Flash:nonsense":   "group/GLM-5.3-Flash:nonsense",
		"group/glm-5.3-flash:high":       "group/glm-5.3-flash:high",
		"GLM-5.3-Flash":                  "GLM-5.3-Flash",
		"group/GLM-5.3-Flash:xhigh[1m]":  "group/glm-5.3-flash:xhigh[1m]",
		"group/GLM-5.3-Flash:low":        "group/glm-5.3-flash:low",
		"group/GLM-5.3-Flash-and-more":   "group/GLM-5.3-Flash-and-more",
		"group/glm-5.3-flash-and-more":   "group/glm-5.3-flash-and-more",
		"group/":                         "group/",
		"group/GLM-5.3-Flash:high:extra": "group/GLM-5.3-Flash:high:extra",
	} {
		if got := CanonicalRef(in); got != want {
			t.Errorf("CanonicalRef(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"group/glm-5.3-flash":          "group/GLM-5.3-Flash",
		"group/glm-5.3-flash:high[1m]": "group/GLM-5.3-Flash:high[1m]",
		"group/glm-5.3-FLASH":          "group/GLM-5.3-Flash",
		"group/other":                  "group/other",
		"relay/m1":                     "relay/m1",
	} {
		if got := PublicRef(in); got != want {
			t.Errorf("PublicRef(%q) = %q, want %q", in, got, want)
		}
	}
	if gid, ok := GroupFor("GLM-5.3-Flash"); !ok || gid != "group/glm-5.3-flash" {
		t.Errorf("GroupFor: %s %v", gid, ok)
	}
	// listed as a name its id isn't: that name, bare too, reaches it
	if err := relist(t, "glm-5.3-flash", "Flash-Fast"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"Flash-Fast", "flash-fast"} {
		if gid, ok := GroupFor(id); !ok || gid != "group/glm-5.3-flash" {
			t.Errorf("GroupFor(%s): %s %v", id, gid, ok)
		}
	}
	if found, _, ok := FindGroup("group/FLASH-FAST"); !ok || found.ID != "glm-5.3-flash" {
		t.Errorf("FindGroup by its new name: %v %s", ok, found.ID)
	}
	shown, _ = CatalogFor("claude")
	if !slices.ContainsFunc(BareEntries(shown), func(b Bare) bool { return b.ID == "Flash-Fast" && shown[b.Of].Group == "glm-5.3-flash" }) {
		t.Errorf("bare ids: %v", BareEntries(shown))
	}
	// listed by its id again: as it was before any of it
	if err := relist(t, "glm-5.3-flash", ""); err != nil {
		t.Fatal(err)
	}
	if r := listedGroup(t, "glm-5.3-flash").Ref(); r != "group/glm-5.3-flash" {
		t.Fatalf("cleared, ref %s", r)
	}
	if _, _, ok := FindGroup("group/Flash-Fast"); ok {
		t.Error("still found by the name it was listed as")
	}
	if got := CanonicalRef("group/GLM-5.3-Flash"); got != "group/GLM-5.3-Flash" {
		t.Errorf("cleared, CanonicalRef: %s", got)
	}
}

// A listed name never names another group: no other group's id, former
// id or listed name, in any case; no id a group takes later is another
// group's listed name; nothing an agent's config can't hold, and nothing
// for a group magpie found, whose id is its model's. A copy or a share of
// a listed group is listed by its own id.
func TestGroupListedAsNeverShadows(t *testing.T) {
	listedHome(t)
	if err := relist(t, "glm-5.3-flash", "Flash-Fast"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"GLM-5.3-FLASH", "glm-5.3-flash", "flash-fast", "FLASH-FAST", "has space", "a/b", "a:b", "-x", ".x", "x[1m]", "auto-glm", "AUTO-x", "星", "x*", strings.Repeat("x", 101)} {
		if err := relist(t, "other", bad); err == nil {
			t.Errorf("other listed as %q", bad)
		}
	}
	if err := SaveGroup(Group{ID: "flash-fast", Name: "Taken", Members: []string{"relay/m2"}}); err == nil || !strings.Contains(err.Error(), "listed as") {
		t.Errorf("a new group took a listed name for its id: %v", err)
	}
	if err := RenameGroup("other", "FLASH-FAST"); err == nil {
		t.Error("a rename took a listed name for its id")
	}
	// a former id is the group's while no other takes it
	if err := RenameGroup("other", "other2"); err != nil {
		t.Fatal(err)
	}
	if err := relist(t, "glm-5.3-flash", "Other"); err == nil {
		t.Error("listed as another group's former id")
	}
	// the same name in another case on the same group is fine
	if err := relist(t, "glm-5.3-flash", "FLASH-fast"); err != nil {
		t.Fatal(err)
	}
	if err := relist(t, "glm-5.3-flash", "glm-5.3-flash"); err != nil {
		t.Fatal(err)
	}
	if l := listedGroup(t, "glm-5.3-flash").ListedAs; l != "" {
		t.Fatalf("listed as its own id kept as %q", l)
	}
	if err := relist(t, "glm-5.3-flash", "GLM-5.3-Flash"); err != nil {
		t.Fatal(err)
	}
	c, err := CopyGroup("glm-5.3-flash", "")
	if err != nil {
		t.Fatal(err)
	}
	if c.ListedAs != "" || c.Ref() != "group/"+c.ID {
		t.Errorf("a copy listed as %q (%s)", c.ListedAs, c.Ref())
	}
	sg, err := sharedGroup("glm-5.3-flash")
	if err != nil {
		t.Fatal(err)
	}
	if sg.Group.ListedAs != "" {
		t.Errorf("shared listed as %q", sg.Group.ListedAs)
	}
	if err := SaveGroup(Group{ID: "auto-m1", Name: "m1", Members: []string{"relay/m1"}, ListedAs: "M1"}); err == nil {
		t.Error("a found group's id listed as a name of its own")
	}
}

// What each agent's list says of a group follows the name it is listed
// as, as it follows a rename (renameGroupPicks): the lists name it by its
// catalog id. A rename keeps the listed name.
func TestGroupListedAsMovesPicks(t *testing.T) {
	listedHome(t)
	s := settings.Load()
	s.PickedModels = map[string][]string{"pi": {"group/glm-5.3-flash", "relay/m1"}}
	s.OrderedModels = map[string][]string{"claude": {"relay/m2", "group/glm-5.3-flash"}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	check := func(when, ref string) {
		t.Helper()
		s := settings.Load()
		if got := s.PickedModels["pi"]; !slices.Contains(got, ref) {
			t.Errorf("%s: picked %v, want %s", when, got, ref)
		}
		if got := s.OrderedModels["claude"]; !slices.Equal(got, []string{"relay/m2", ref}) {
			t.Errorf("%s: order %v", when, got)
		}
		if shown, _ := CatalogFor("pi"); !slices.Contains(ids(shown), ref) {
			t.Errorf("%s: pi shown %v", when, ids(shown))
		}
	}
	if err := relist(t, "glm-5.3-flash", "GLM-5.3-Flash"); err != nil {
		t.Fatal(err)
	}
	check("listed", "group/GLM-5.3-Flash")
	if err := RenameGroup("glm-5.3-flash", "glm-flash"); err != nil {
		t.Fatal(err)
	}
	if g := listedGroup(t, "glm-flash"); g.Ref() != "group/GLM-5.3-Flash" {
		t.Fatalf("renamed, listed as %s", g.Ref())
	}
	if found, _, ok := FindGroup("group/GLM-5.3-Flash"); !ok || found.ID != "glm-flash" {
		t.Fatalf("renamed, found %v %s", ok, found.ID)
	}
	check("renamed", "group/GLM-5.3-Flash")
	if err := relist(t, "glm-flash", ""); err != nil {
		t.Fatal(err)
	}
	check("cleared", "group/glm-flash")
}
