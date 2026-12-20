package davsync

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A routing group's manual stage pin (Group.First — an account or folded
// parent member pinned on the Routing stage) is this computer's own (chen
// on Discord: after updates / sync pulls, the manually pinned provider was
// forgotten). A sync bringing another computer's group edits in keeps this
// computer's pin, pinning here pushes nothing to the server, and another
// computer's pin never arrives here.
func TestGroupFirstStaysOnEachComputer(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.Error != "" {
			t.Fatalf("sync: %q", v.Error)
		}
	}
	firstOf := func(t *testing.T, id string) (string, string) {
		t.Helper()
		gs, err := provider.StoredGroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range gs {
			if g.ID == id {
				return g.First, g.Note
			}
		}
		t.Fatalf("group %q not found in %+v", id, gs)
		return "", ""
	}

	// Computer a creates providers + group and syncs first (no pin on a).
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	for _, p := range []provider.Provider{
		{ID: "alpha", Name: "Alpha", Key: "ka", Chat: "https://alpha.test/v1", Models: []string{"m"}},
		{ID: "beta", Name: "Beta", Key: "kb", Chat: "https://beta.test/v1", Models: []string{"m"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "Smart", Members: []string{"alpha/m", "beta/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now(t)

	// Computer b joins and pins beta's key on the Routing stage.
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now(t)
	Dismiss()
	pinB := "beta/" + provider.KeyID("kb")
	if err := provider.FirstInGroup("smart", pinB); err != nil {
		t.Fatal(err)
	}
	// Pinning locally does not upload a change to the server.
	puts := fake.puts
	now(t)
	if fake.puts != puts {
		t.Fatalf("b's local Group.First went up: %d puts, was %d", fake.puts, puts)
	}
	if got, _ := firstOf(t, "smart"); got != pinB {
		t.Fatalf("b's pin lost on no-op sync: %q", got)
	}

	// Computer a pins alpha locally and edits the group's note, then syncs.
	a.use(t)
	now(t)
	if got, _ := firstOf(t, "smart"); got != "" {
		t.Fatalf("a received b's pin: %q", got)
	}
	pinA := provider.FirstMemberPrefix + "alpha/m"
	if err := provider.FirstInGroup("smart", pinA); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "smart", Name: "Smart", Note: "updated-on-a", Members: []string{"alpha/m", "beta/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	now(t)
	if got, _ := firstOf(t, "smart"); got != pinA {
		t.Fatalf("a lost its own pin after push: %q", got)
	}

	// Computer b pulls a's note edit: b gets the note and keeps its own pinB (never wiped or replaced by pinA).
	b.use(t)
	now(t)
	if got, note := firstOf(t, "smart"); got != pinB || note != "updated-on-a" {
		t.Fatalf("b after pull: first=%q note=%q, want first=%q note=updated-on-a", got, note, pinB)
	}
}
