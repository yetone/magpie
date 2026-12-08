package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// plugins#2199: a provider switched off in magpie, signed in to again, kept
// the list of the account before (Gemini 4 Hydrogen alone), and the
// editor's Fetch models said "0 models · same as last time": the user's own
// refresh was quiet too. The user's refresh of a provider (UserRefresh,
// ProvidersAsking with its id) asks it, switched off or not; a listing
// magpie begins itself, and an ask that isn't the user's refresh, still
// asks it nothing.
func TestUserRefreshAsksProviderSwitchedOff(t *testing.T) {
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
	was := ListingOff
	t.Cleanup(func() { ListingOff = was })
	ListingOff = nil
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	has := func(ps []Provider, id string) bool {
		t.Helper()
		i := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == "fakeco" })
		if i < 0 {
			t.Fatalf("Providers = %+v", ps)
		}
		return slices.ContainsFunc(ps[i].Models, func(m Model) bool { return m.ID == id })
	}
	if ps, err := Providers(ctx); err != nil || !has(ps, "fake-extra") {
		t.Fatalf("switched on, Providers = %+v, %v", ps, err)
	}

	ListingOff = func() []string { return []string{"fakeco"} }
	name.Store("newer")
	before := hits.Load()
	// magpie's own listing, and an ask that isn't the user's refresh
	for _, ask := range []func() ([]Provider, error){
		func() ([]Provider, error) { return Providers(ctx) },
		func() ([]Provider, error) { return ProvidersAsking(ctx, "fakeco") },
	} {
		ps, err := ask()
		if n := hits.Load() - before; n != 0 {
			t.Fatalf("switched off, the vendor was asked %d times by a listing that isn't the user's refresh", n)
		}
		if err != nil || !has(ps, "fake-extra") || has(ps, "fake-newer") {
			t.Fatalf("switched off, the list told last went: %+v, %v", ps, err)
		}
	}

	// the user's Fetch models of it
	ps, err := ProvidersAsking(UserRefresh(ctx), "fakeco")
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() == before || !has(ps, "fake-newer") {
		t.Fatalf("switched off, the user's refresh kept the old list: %+v (vendor asked %d times)", ps, hits.Load()-before)
	}
	// and the list it got is the one kept, for the listings after it
	before = hits.Load()
	if ps, err := Providers(ctx); err != nil || !has(ps, "fake-newer") || hits.Load() != before {
		t.Fatalf("after the refresh, Providers = %+v, %v (vendor asked %d times)", ps, err, hits.Load()-before)
	}
}
