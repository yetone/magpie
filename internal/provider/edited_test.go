package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

// A provider's Edited is when the user last changed it: a change of
// theirs stamps it, and magpie's own (a list fetched and a pick it no
// longer serves set aside, Luxzinw on X), a save that changes nothing,
// and another computer's providers brought in by a sync keep the stamp
// they had.
func TestEditedOnlyByTheUser(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	var list atomic.Value
	list.Store(`{"data":[{"id":"m-alpha"},{"id":"m-beta"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(list.Load().(string)))
	}))
	defer srv.Close()
	find := func(id string) Provider {
		t.Helper()
		ps, err := Stored()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == id })
		if i < 0 {
			t.Fatalf("no %s", id)
		}
		return ps[i]
	}

	start := time.Now()
	if err := Save(Provider{ID: "office", Name: "Office", Preset: RemoteMagpiePreset, Chat: srv.URL, Key: "sk"}); err != nil {
		t.Fatal(err)
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	added := find("office").Edited
	if added.Before(start) {
		t.Fatalf("a provider added isn't stamped: %v", added)
	}
	relay := find("relay").Edited

	// the user's picks: stamped, the other provider not
	p := find("office")
	if _, _, err := p.Refetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	p = find("office")
	p.Models = []string{"m-alpha", "m-beta"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	picked := find("office").Edited
	if !picked.After(added) {
		t.Fatalf("picks made by hand: edited %v, was %v", picked, added)
	}
	if got := find("relay").Edited; !got.Equal(relay) {
		t.Fatalf("relay, untouched, edited %v, was %v", got, relay)
	}

	// saved as it is (an editor's Save with nothing changed): kept
	if err := Save(find("office")); err != nil {
		t.Fatal(err)
	}
	if got := find("office").Edited; !got.Equal(picked) {
		t.Fatalf("saved unchanged: edited %v, was %v", got, picked)
	}

	// the list fetched, a pick set aside by magpie: kept
	list.Store(`{"data":[{"id":"m-alpha"}]}`)
	p = find("office")
	if _, dropped, err := p.Refetch(context.Background()); err != nil || !slices.Equal(dropped, []string{"m-beta"}) {
		t.Fatalf("refetch dropped %v, %v", dropped, err)
	}
	if p = find("office"); !slices.Equal(p.Delisted, []string{"m-beta"}) || !p.Edited.Equal(picked) {
		t.Fatalf("after the fetch: set aside %v, edited %v, was %v", p.Delisted, p.Edited, picked)
	}

	// another computer's, brought in by a sync: as edited there
	there := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ps, _ := Stored()
	for i := range ps {
		ps[i].Edited = there
		if ps[i].ID == "relay" {
			ps[i].Models = []string{"gpt-5"}
		}
	}
	if err := Mirror(ps, nil); err != nil {
		t.Fatal(err)
	}
	if got := find("relay"); !got.Edited.Equal(there) || !slices.Equal(got.Models, []string{"gpt-5"}) {
		t.Fatalf("brought in: edited %v, picks %v", got.Edited, got.Models)
	}
}
