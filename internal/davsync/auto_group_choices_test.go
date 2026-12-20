package davsync

import (
	"context"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
)

// huipeng on Discord: the providers synced to another computer unlisted,
// but "of one" stayed off there, so the models only they serve had no
// auto/* group. The choices about found groups sync with the providers.
func TestSyncAutoGroupChoices(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (bool, bool, []string) {
		return provider.AutoGroupsOn(), provider.AutoGroupsOfOneOn(), provider.AutoGroupSkip()
	}
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	for _, id := range []string{"one", "two"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Chat: "https://" + id + ".example.com/v1", Key: "k-" + id, Models: []string{"m-" + id}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetAutoGroupsOfOne(true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroupSkip([]string{"two"}); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	now(t)

	b.use(t)
	Configure(cfg)
	now(t)
	if on, one, skip := state(); !on || !one || !slices.Equal(skip, []string{"two"}) {
		t.Fatalf("b after joining: on=%v ofOne=%v skip=%v", on, one, skip)
	}
	puts := fake.puts
	now(t)
	if fake.puts != puts {
		t.Fatal("b pushed back the choices it brought in")
	}

	// only the choices change on b: a gets them
	if err := provider.SetAutoGroupsOfOne(false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAutoGroups(false); err != nil {
		t.Fatal(err)
	}
	now(t)
	if fake.puts != puts+1 {
		t.Fatalf("b's choices not pushed (%d puts)", fake.puts-puts)
	}
	a.use(t)
	now(t)
	if on, one, skip := state(); on || one || !slices.Equal(skip, []string{"two"}) {
		t.Fatalf("a after b changed them: on=%v ofOne=%v skip=%v", on, one, skip)
	}
}

// A computer left at the defaults hashes its providers as a magpie before
// the choices did, so updating never makes a sync of nothing.
func TestAutoGroupDefaultsHashAsBefore(t *testing.T) {
	b := backup.Bundle{Providers: []provider.Provider{{ID: "one", Name: "one", Chat: "https://one.example.com/v1"}}}
	before := hashes(b)["providers"]
	b.AutoGroups = &provider.AutoGroupChoices{}
	if got := hashes(b)["providers"]; got != before {
		t.Fatal("the default choices changed the providers' hash")
	}
	b.AutoGroups = &provider.AutoGroupChoices{OfOne: true}
	if got := hashes(b)["providers"]; got == before {
		t.Fatal("of one on left the providers' hash as it was")
	}
	// the preview names one item, auto/*, not the choices' fields
	var named []string
	for _, it := range itemsOf(b, "providers") {
		if it.Kind == "autoGroups" {
			named = append(named, it.Name)
		}
	}
	if !slices.Equal(named, []string{"auto/*"}) {
		t.Fatalf("preview items: %v", named)
	}
}

// A side with none, a magpie before them, says nothing: the other side's
// stand. Otherwise the side that changed them wins, as an order does.
func TestJoinAutoGroups(t *testing.T) {
	on := &provider.AutoGroupChoices{OfOne: true}
	off := &provider.AutoGroupChoices{}
	for _, c := range []struct {
		name      string
		b, l, r   *provider.AutoGroupChoices
		newer     bool
		want      *provider.AutoGroupChoices
		fromThere bool
	}{
		{"older server", on, on, nil, false, on, false},
		{"older here", nil, nil, on, false, on, true},
		{"same", off, on, on, false, on, false},
		{"changed there", off, off, on, true, on, true},
		{"changed here", off, on, off, false, on, false},
		{"both, here newer", nil, on, off, true, on, false},
		{"both, there newer", nil, on, off, false, off, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var j joined
			got := joinAutoGroups(c.b, c.l, c.r, c.newer, &j)
			if got != c.want || j.fromThere != c.fromThere {
				t.Fatalf("got %+v fromThere=%v, want %+v %v", got, j.fromThere, c.want, c.fromThere)
			}
		})
	}
}
