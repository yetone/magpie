package groupshare

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A shared group renamed is shared still, at the same link: its next
// update goes there, whoever has the link gets it, and one imported is
// told of newer versions as before.
func TestRenamedGroupKeepsItsLink(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, token := shareHere(t)
	setGroup(t, "taken", "myrelay/x")
	if err := Imported("taken", Page{ID: "abcdefghijzz", Version: 4, Title: "Theirs"}, Own{}); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{"mine": "yours", "taken": "borrowed"} {
		if err := provider.RenameGroup(from, to); err != nil {
			t.Fatal(err)
		}
	}
	got := Shared()
	if len(got) != 1 || got["yours"].ID != m.ID || got["yours"].Version != 1 {
		t.Fatalf("shared: %+v, want yours at %s", got, m.ID)
	}
	if f := Sources(); len(f) != 1 || f["borrowed"].Version != 4 {
		t.Errorf("imported: %+v", f)
	}
	if now, err := Token("yours"); err != nil || now != token {
		t.Errorf("its token changed (%v)", err)
	}
	up, err := Publish(ctx, "yours", m.Meta)
	if err != nil || up.ID != m.ID || up.Version != 2 || len(s.groups) != 1 {
		t.Errorf("updated at %s, version %d (%v), %d links", up.ID, up.Version, err, len(s.groups))
	}
	// a group made under the id it had is not shared
	setGroup(t, "mine", "myrelay/x")
	if got := Shared(); len(got) != 1 {
		t.Errorf("shared: %+v", got)
	}
}

// Renamed on another computer, it comes through a sync under its new id,
// and is the group shared from here too.
func TestGroupRenamedElsewhereKeepsItsLink(t *testing.T) {
	newSite(t)
	m, _ := shareHere(t)
	g := groupHere(t, "mine")
	g.ID, g.Former = "yours", []string{"mine"}
	if err := provider.Mirror(provider.All(), []provider.Group{g}); err != nil {
		t.Fatal(err)
	}
	if got := Shared(); len(got) != 1 || got["yours"].ID != m.ID {
		t.Errorf("shared: %+v", got)
	}
	if r, err := read(); err != nil || len(r.Retired) != 0 {
		t.Errorf("set aside: %d (%v)", len(r.Retired), err)
	}
}

// A magpie before this left the record behind on a rename. It is found by
// the id the group had, unless that is another group's, or the renamed one
// was shared again since.
func TestGroupRenamedBeforeGetsItsLinkBack(t *testing.T) {
	newSite(t)
	ctx := context.Background()
	renameAsBefore := func() {
		t.Helper()
		defer func(f func(from, to string)) { provider.GroupRenamed = f }(provider.GroupRenamed)
		provider.GroupRenamed = nil
		if err := provider.RenameGroup("mine", "yours"); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := shareHere(t)
	renameAsBefore()
	up, err := Publish(ctx, "yours", m.Meta)
	if err != nil || up.ID != m.ID || up.Version != 2 {
		t.Errorf("updated at %s, version %d (%v), want %s", up.ID, up.Version, err, m.ID)
	}

	m, _ = shareHere(t)
	renameAsBefore()
	setGroup(t, "mine", "myrelay/y")
	if got := Shared(); len(got) != 1 || got["mine"].ID != m.ID {
		t.Errorf("another group has the id: %+v", got)
	}

	m, _ = shareHere(t)
	renameAsBefore()
	if err := change(func(r *record) { r.Mine["yours"] = Mine{ID: "abcdefghijzz", Version: 1} }); err != nil {
		t.Fatal(err)
	}
	if got := Shared(); len(got) != 1 || got["yours"].ID != "abcdefghijzz" {
		t.Errorf("shared again since: %+v", got)
	}
}
