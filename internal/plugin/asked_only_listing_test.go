package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// 🙌DPRK🙌 on Discord: Google banned an Antigravity account that had only
// been added in magpie. A provider that acts only when asked
// (ListingAskedOnly) is asked its models on a sign-in to it and on the
// user's fetch (ProvidersAsking), never by a listing magpie begins itself:
// the hourly one, a start's, one after a plugin changed. Each account's own
// list is the one it told last meanwhile.
func TestAskedOnlyListedWhenAsked(t *testing.T) {
	sandbox(t)
	var hits atomic.Int32
	var name atomic.Value
	name.Store("extra")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, name.Load())
	}))
	defer srv.Close()
	t.Setenv("FAKE_MODELS", srv.URL+"/models")
	wasOff, wasAsked := ListingOff, ListingAskedOnly
	t.Cleanup(func() { ListingOff, ListingAskedOnly = wasOff, wasAsked })
	ListingOff = nil
	ListingAskedOnly = func() []string { return []string{"fakeco"} }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"k1", "k2"} {
		if _, err := APIKey(ctx, "fakeco", 0, nil, k, NewAccount); err != nil {
			t.Fatal(err)
		}
	}
	has := func(ps []Provider, id string) bool {
		t.Helper()
		if len(ps) != 1 {
			t.Fatalf("Providers = %+v", ps)
		}
		return slices.ContainsFunc(ps[0].Models, func(m Model) bool { return m.ID == id })
	}
	second := func(ps []Provider) []string {
		t.Helper()
		if len(ps) != 1 || len(ps[0].Accounts) != 2 {
			t.Fatalf("Providers = %+v", ps)
		}
		return ps[0].Accounts[1].Models
	}

	// signed in just now: asked
	ps, err := Providers(ctx)
	if err != nil || !has(ps, "fake-extra") || hits.Load() == 0 {
		t.Fatalf("signed in, Providers = %+v, %v (hits %d)", ps, err, hits.Load())
	}
	if !slices.Contains(second(ps), "fake-extra") {
		t.Fatalf("signed in, the second account's list = %v", second(ps))
	}

	// magpie's own listing, as the hourly one: asked nothing, each list
	// as told last
	name.Store("newer")
	before := hits.Load()
	ps, err = Providers(ctx)
	if n := hits.Load() - before; n != 0 {
		t.Fatalf("magpie's own listing asked the vendor %d times", n)
	}
	if err != nil || !has(ps, "fake-extra") || has(ps, "fake-newer") || ps[0].FellBack {
		t.Fatalf("magpie's own listing, the list told last went: %+v, %v", ps, err)
	}
	if l := second(ps); !slices.Contains(l, "fake-extra") {
		t.Fatalf("magpie's own listing, the second account's own list went: %v", l)
	}

	// the user's fetch: asked
	if ps, err = ProvidersAsking(ctx, "fakeco"); err != nil || !has(ps, "fake-newer") || hits.Load() == before {
		t.Fatalf("the user's fetch, ProvidersAsking = %+v, %v (hits %d)", ps, err, hits.Load())
	}

	// a magpie started again lists in the background (Cached): asked
	// nothing, the list kept on disk shown
	name.Store("started")
	before = hits.Load()
	startAgain := func() {
		provMu.Lock()
		provCache, provGood, provTried, provScope = nil, false, false, listScope{}
		provMu.Unlock()
		Cached()
		Refreshed()
		provMu.Lock()
		good := provGood
		provMu.Unlock()
		if !good {
			t.Fatal("no listing was kept after a start: the test asks nothing")
		}
	}
	startAgain()
	if n := hits.Load() - before; n != 0 {
		t.Fatalf("a start asked the vendor %d times", n)
	}
	if ps := Cached(); !has(ps, "fake-newer") || has(ps, "fake-started") || !slices.Contains(second(ps), "fake-newer") {
		t.Fatalf("after a start, Cached = %+v", ps)
	}

	// none kept on disk either: the catalog's models, still asked nothing
	if err := os.Remove(providersPath()); err != nil {
		t.Fatal(err)
	}
	startAgain()
	if n := hits.Load() - before; n != 0 {
		t.Fatalf("a start with no list kept asked the vendor %d times", n)
	}
	if ps := Cached(); !has(ps, "fake-1") || has(ps, "fake-started") {
		t.Fatalf("after a start with no list kept, Cached = %+v", ps)
	}

	// another account signed in to: asked, once
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k3", NewAccount); err != nil {
		t.Fatal(err)
	}
	if _, err = Providers(ctx); err != nil || hits.Load() == before {
		t.Fatalf("a sign-in, the vendor wasn't asked: %v", err)
	}
	before = hits.Load()
	if _, err = Providers(ctx); err != nil || hits.Load() != before {
		t.Fatalf("the listing after the sign-in's asked again: %v (hits %d, was %d)", err, hits.Load(), before)
	}
}
