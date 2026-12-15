package davsync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// syncedPair is two computers syncing through one fake S3, with a Remote
// magpie both are connected to, whose list the test sets.
type syncedPair struct {
	a, b computer
	list *atomic.Value
	cfg  Config
}

func newSyncedPair(t *testing.T) *syncedPair {
	t.Helper()
	f, srv := newFakeS3(t)
	list := &atomic.Value{}
	list.Store(`{"data":[{"id":"m-alpha"},{"id":"m-beta"},{"id":"m-gamma"}]}`)
	office := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(list.Load().(string)))
	}))
	t.Cleanup(office.Close)
	s := &syncedPair{a: newComputer(t), b: newComputer(t), list: list, cfg: f.config(srv)}

	// a has the Remote magpie (on this computer's loopback in the test,
	// synced as one on the LAN is) and another provider, its picks made
	// from the list; b joins and takes them, and fetches the list too
	s.a.use(t)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: office.URL, Key: "sk-office", SyncLocal: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "https://relay.example/v1", Key: "k1", Models: []string{"gpt-5"}}); err != nil {
		t.Fatal(err)
	}
	s.fetch(t)
	pick(t, "office", "m-alpha", "m-beta")
	if err := Configure(s.cfg); err != nil {
		t.Fatal(err)
	}
	s.sync(t, s.a)
	s.b.use(t)
	if err := Configure(s.cfg); err != nil {
		t.Fatal(err)
	}
	s.sync(t, s.b)
	s.fetch(t)
	s.sync(t, s.b)
	s.sync(t, s.a)
	for _, c := range []computer{s.a, s.b} {
		c.use(t)
		if got, want := picksOf(t), []string{"office=m-alpha,m-beta/sk-office", "relay=gpt-5/k1"}; !slices.Equal(got, want) {
			t.Fatalf("%s set up: %v, want %v", c, got, want)
		}
	}
	return s
}

// sync syncs c, and is what its last sync replaced here.
func (s *syncedPair) sync(t *testing.T, c computer) []string {
	t.Helper()
	c.use(t)
	if err := Now(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := Status().Notice; n != nil && !n.Restored {
		return n.Here
	}
	return nil
}

// fetch fetches the Remote magpie's list here, as magpie does by itself
// every 10 minutes.
func (s *syncedPair) fetch(t *testing.T) {
	t.Helper()
	p, err := provider.Find("office")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Refetch(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// earlier puts providers.json's time back by d, as a change made d ago.
func earlier(t *testing.T, d time.Duration) {
	t.Helper()
	at := time.Now().Add(-d)
	if err := os.Chtimes(provider.Path(), at, at); err != nil {
		t.Fatal(err)
	}
}

// Luxzinw on X: two computers on one Remote magpie. The models are picked
// by hand on one; on the other, the timed fetch of the Remote magpie's
// list takes a pick it no longer serves out by itself, a minute later.
// That computer's providers.json was then the one written last, and its
// sync put its older picks over the hand-made ones ("Replaced here by
// newer ones from another computer: providers"). A list fetched is no
// edit: the picks made by hand stay, on both computers.
func TestListFetchedNeverReplacesPicksMadeByHand(t *testing.T) {
	s := newSyncedPair(t)

	s.a.use(t)
	pick(t, "office", "m-alpha", "m-gamma")
	earlier(t, time.Minute)
	s.b.use(t)
	s.list.Store(`{"data":[{"id":"m-alpha"},{"id":"m-gamma"}]}`)
	s.fetch(t) // m-beta set aside here: magpie's change, not the user's
	if got := picksOf(t); !slices.Equal(got, []string{"office=m-alpha/sk-office", "relay=gpt-5/k1"}) {
		t.Fatalf("b after its fetch: %v", got)
	}

	s.sync(t, s.b)
	if here := s.sync(t, s.a); slices.Contains(here, "providers") {
		t.Fatalf("a's providers replaced by b's fetched list: %v", here)
	}
	want := []string{"office=m-alpha,m-gamma/sk-office", "relay=gpt-5/k1"}
	if got := picksOf(t); !slices.Equal(got, want) {
		t.Fatalf("a's picks: %v, want %v", got, want)
	}
	s.sync(t, s.b)
	if got := picksOf(t); !slices.Equal(got, want) {
		t.Fatalf("b's picks: %v, want %v", got, want)
	}
}

// Providers changed on two computers between syncs each keep the change
// made to them: one computer's edit of one provider never takes another's
// edit of another provider away.
func TestEditsOfTwoProvidersBothStay(t *testing.T) {
	s := newSyncedPair(t)

	s.a.use(t)
	pick(t, "office", "m-gamma")
	s.b.use(t)
	pick(t, "relay", "gpt-5", "o3")

	s.sync(t, s.b)
	if here := s.sync(t, s.a); len(here) > 0 {
		t.Fatalf("a: %v replaced", here)
	}
	want := []string{"office=m-gamma/sk-office", "relay=gpt-5,o3/k1"}
	if got := picksOf(t); !slices.Equal(got, want) {
		t.Fatalf("a: %v, want %v", got, want)
	}
	s.sync(t, s.b)
	if got := picksOf(t); !slices.Equal(got, want) {
		t.Fatalf("b: %v, want %v", got, want)
	}
}

// One provider edited on both computers is the one edited last, whichever
// computer syncs first: not the one whose sync came last.
func TestLastEditOfAProviderStays(t *testing.T) {
	s := newSyncedPair(t)

	s.a.use(t)
	pick(t, "office", "m-gamma")
	s.b.use(t)
	pick(t, "office", "m-beta", "m-gamma") // the later edit

	s.sync(t, s.a)
	if here := s.sync(t, s.b); len(here) > 0 {
		t.Fatalf("b's later edit replaced: %v", here)
	}
	want := []string{"office=m-beta,m-gamma/sk-office", "relay=gpt-5/k1"}
	if got := picksOf(t); !slices.Equal(got, want) {
		t.Fatalf("b: %v, want %v", got, want)
	}
	// the server's copy, a's older edit, was replaced, and kept aside
	if n := Status().Notice; n == nil || !slices.Contains(n.There, "providers") {
		t.Fatalf("b's notice: %+v", n)
	}
	s.sync(t, s.a)
	if got := picksOf(t); !slices.Equal(got, want) {
		t.Fatalf("a: %v, want %v", got, want)
	}
}
