package provider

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

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// FetchNew, which a start and the Providers page run, asks no list of a
// plugin provider that acts only when asked (AskedOnly), though its
// plugins were never listed; another plugin's it asks.
func TestFetchNewLeavesAskedOnly(t *testing.T) {
	claudeHome(t)
	agy := PluginForTest(PluginID(agyCLIID), agyCLIID)
	other := PluginForTest(PluginID("fakeco"), "fakeco")
	newFetches.Lock()
	due, _ := newDue([]Provider{agy, other})
	newFetches.Unlock()
	ids := []string{}
	for _, f := range due {
		ids = append(ids, f.p.ID)
	}
	if !slices.Contains(ids, other.ID) {
		t.Fatalf("due = %v: the test asks nothing", ids)
	}
	if slices.Contains(ids, agy.ID) {
		t.Fatalf("due = %v: agy's list was asked on magpie's own", ids)
	}
}

// A provider that acts only when asked is listed by the plugins' hourly
// listing no more, and the user's Fetch of its list (its account's fetch)
// asks it.
func TestAskedOnlyFetchedWhenAsked(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	askedOnly["fakeco"] = true
	t.Cleanup(func() { delete(askedOnly, "fakeco") })
	var hits atomic.Int32
	var name atomic.Value
	name.Store("extra")
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, name.Load())
	}))
	defer vendor.Close()
	t.Setenv("FAKE_MODELS", vendor.URL+"/models")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := PluginAPIKey(ctx, "fakeco", 0, nil, "k-123456"); err != nil {
		t.Fatal(err)
	}
	// the sign-in's listing asks it
	if _, err := plugin.Providers(ctx); err != nil || hits.Load() == 0 {
		t.Fatalf("signed in, the vendor wasn't asked: %v", err)
	}
	plugin.Refreshed()
	name.Store("newer")
	before := hits.Load()
	if _, err := relistPlugins(ctx); err != nil {
		t.Fatal(err)
	}
	if n := hits.Load() - before; n != 0 {
		t.Fatalf("the hourly listing asked the vendor %d times", n)
	}
	p, err := Find("fakeco")
	if err != nil || !p.IsPlugin() {
		t.Fatalf("Find(fakeco) = %+v, %v", p, err)
	}
	ms, err := p.Fetch(ctx)
	if err != nil || !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == "fake-newer" }) {
		t.Fatalf("the user's Fetch = %v, %v (hits %d, was %d)", ms, err, hits.Load(), before)
	}
}

// The Refresh of every list (RefreshLists: /api/sync, `magpie sync`) is
// the user's, so a plugin's models hook is told refresh: true, as the
// agy-cli, agy-tui and antigravity plugins need to ask their vendor again.
// The hourly listing and a fetch magpie starts itself (a new provider's)
// tell it nothing.
func TestRefreshListsTellsPluginsToRefresh(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	var told, plain atomic.Int32
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("refresh") == "1" {
			told.Add(1)
		} else {
			plain.Add(1)
		}
		fmt.Fprint(w, "extra")
	}))
	defer vendor.Close()
	t.Setenv("FAKE_MODELS", vendor.URL+"/models")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := PluginAPIKey(ctx, "fakeco", 0, nil, "k-123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	plugin.Refreshed()
	p, err := Find("fakeco")
	if err != nil || !p.IsPlugin() {
		t.Fatalf("Find(fakeco) = %+v, %v", p, err)
	}
	quiet := func(what string, list func() error) {
		t.Helper()
		t0, p0 := told.Load(), plain.Load()
		if err := list(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if n := told.Load() - t0; n != 0 {
			t.Fatalf("%s told the models hook refresh %d times", what, n)
		}
		if plain.Load() == p0 {
			t.Fatalf("%s asked the hook nothing: the test proves nothing", what)
		}
	}
	quiet("the hourly listing", func() error { _, err := relistPlugins(ctx); return err })
	quiet("a fetch magpie starts", func() error { _, err := p.Fetch(ctx); return err })
	t0 := told.Load()
	ls := RefreshLists(ctx)
	if !slices.ContainsFunc(ls, func(l Listed) bool { return l.ID == p.ID && l.Err == nil }) || told.Load() == t0 {
		t.Fatalf("RefreshLists = %+v, the hook told refresh %d times", ls, told.Load()-t0)
	}
}

// #2803: fetching one provider's models waited on every plugin. Sync gives
// each provider eight seconds, less than a stuck models hook can take.
func TestRefreshListsKeepsFastPlugin(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	defer plugin.ListInBackground(plugin.ListInBackground(false)) // as in magpie sync
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, name := range []string{"stuck", "fake"} {
		abs, err := filepath.Abs("../plugin/testdata/" + name + "/index.js")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plugin.Add(ctx, abs); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PluginAPIKey(ctx, "fakeco", 0, nil, "k-123456"); err != nil {
		t.Fatal(err)
	}
	if ps, err := plugin.Providers(ctx); err != nil || len(ps) != 2 {
		t.Fatalf("initial listing = %+v, %v", ps, err)
	}

	// Only fakeco is signed in. It has a new model, while the other
	// plugin's hook would never answer.
	t.Setenv("STUCK_MODELS", "1")
	t.Setenv("FAKE_SEARCHER", "1")
	plugin.Restart()
	if err := plugin.Warm(ctx); err != nil {
		t.Fatal(err)
	}
	got := RefreshLists(ctx)
	if !slices.ContainsFunc(got, func(l Listed) bool { return l.ID == "fakeco" && l.Models > 0 }) {
		t.Fatalf("RefreshLists = %+v; missing healthy fakeco beside stuckco", got)
	}
	p, ok := PluginOf("fakeco")
	if !ok || !slices.ContainsFunc(p.Models, func(m plugin.Model) bool { return m.ID == "fake-search" }) {
		t.Fatalf("fakeco's new model was not kept: %+v", p.Models)
	}
	if plugin.Answered() {
		t.Fatal("fetching fakeco marked the restart's whole listing answered")
	}
}
