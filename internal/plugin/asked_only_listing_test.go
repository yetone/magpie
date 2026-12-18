package plugin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// A plugin installed, updated or switched has its own providers listed
// again, and every other plugin's keep the lists they told: each update of
// any plugin asked every vendor for its models, Antigravity's too.
func TestRestartForListsTheChangedPlugin(t *testing.T) {
	sandbox(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "extra")
	}))
	defer srv.Close()
	t.Setenv("FAKE_MODELS", srv.URL+"/models")
	logf := filepath.Join(t.TempDir(), "logco.log")
	t.Setenv("LOGCO_LOG", logf)
	wasOff, wasAsked := ListingOff, ListingAskedOnly
	t.Cleanup(func() { ListingOff, ListingAskedOnly = wasOff, wasAsked })
	ListingOff, ListingAskedOnly = nil, nil
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"opencode-logco-auth","version":"1.0.0","type":"module","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(`import { appendFileSync } from "node:fs"
export const Logco = async () => ({
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.logco ??= { name: "Logco", npm: "@ai-sdk/openai-compatible", api: "http://127.0.0.1:9/v1", models: { "log-1": { name: "Log 1" } } }
  },
  provider: { id: "logco", async models(p) { appendFileSync(process.env.LOGCO_LOG, "asked\n"); return p.models } },
  auth: { provider: "logco", methods: [{ type: "api", label: "API key" }] },
})
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fake, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, fake); err != nil {
		t.Fatal(err)
	}
	logco := filepath.Join(dir, "index.js")
	if _, err := Add(ctx, logco); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "logco", 0, nil, "l1", NewAccount); err != nil {
		t.Fatal(err)
	}
	asked := func() int {
		b, _ := os.ReadFile(logf)
		return strings.Count(string(b), "asked")
	}
	listed := func() []Provider {
		t.Helper()
		Cached()
		Refreshed()
		return Cached()
	}
	ps := listed()
	if hits.Load() == 0 || asked() == 0 || len(ps) != 2 {
		t.Fatalf("each plugin listed: fakeco %d, logco %d, %+v", hits.Load(), asked(), ps)
	}

	// logco added again, as an update installs it: logco alone is asked
	h, l := hits.Load(), asked()
	if _, err := Add(ctx, logco); err != nil {
		t.Fatal(err)
	}
	ps = listed()
	if asked() == l {
		t.Fatal("logco, added again, wasn't listed: the test asks nothing")
	}
	if n := hits.Load() - h; n != 0 {
		t.Fatalf("logco added again, fakeco was asked %d times", n)
	}
	i := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == "fakeco" })
	if i < 0 || !slices.ContainsFunc(ps[i].Models, func(m Model) bool { return m.ID == "fake-extra" }) || ps[i].FellBack {
		t.Fatalf("logco added again, fakeco's list went: %+v", ps)
	}

	// every plugin changed (Restart, as a Bun update): every one is asked
	h = hits.Load()
	Restart()
	listed()
	if hits.Load() == h {
		t.Fatal("Restart listed fakeco no more")
	}
}

// The agy-cli, agy-tui and antigravity plugins keep each account's list
// and ask their vendor again only at a sign-in, with no list kept, or
// when their models hook is told refresh: true. The user's refresh tells
// the providers it asks (UserRefresh with ProvidersAsking), and nothing
// else does: a listing magpie begins itself, a fetch that isn't the
// user's, or the other providers in the user's listing.
func TestUserRefreshTellsTheModelsHook(t *testing.T) {
	sandbox(t)
	var told, plain atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("refresh") == "1" {
			told.Add(1)
		} else {
			plain.Add(1)
		}
		fmt.Fprint(w, "extra")
	}))
	defer srv.Close()
	t.Setenv("FAKE_MODELS", srv.URL+"/models")
	wasOff, wasAsked := ListingOff, ListingAskedOnly
	t.Cleanup(func() { ListingOff, ListingAskedOnly = wasOff, wasAsked })
	ListingOff, ListingAskedOnly = nil, nil
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	step := func(what string, list func() error, wantTold bool) {
		t.Helper()
		t0, p0 := told.Load(), plain.Load()
		if err := list(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got := told.Load() - t0; (got > 0) != wantTold {
			t.Fatalf("%s: the hook was told refresh %d times (asked plainly %d)", what, got, plain.Load()-p0)
		}
		if told.Load()-t0+plain.Load()-p0 == 0 {
			t.Fatalf("%s: the hook asked nothing, so the test proves nothing", what)
		}
	}
	listing := func(c context.Context, ids ...string) func() error {
		return func() error { _, err := ProvidersAsking(c, ids...); return err }
	}
	step("magpie's own listing", listing(ctx), false)
	step("a fetch that isn't the user's", listing(ctx, "fakeco"), false)
	step("a listing with the user's mark asking no provider", listing(UserRefresh(ctx)), false)
	step("the user's refresh", listing(UserRefresh(ctx), "fakeco"), true)
	step("magpie's own listing after it", listing(ctx), false)
}

// #10574 (ghostg00): agy-tui 0.1.86 said its models take PDFs, and
// magpie kept sending a PDF as "[attachment application/pdf]" after the
// update: a provider that acts only when asked was asked nothing in a
// listing magpie began itself, the one after a plugin's update included,
// so its models kept the capabilities they were listed with. A plugin
// that says it makes its list of what it keeps (provider.localModels) is
// asked that list in every such listing, told local: no sign-in renewed,
// no fetch let out. One that doesn't say so is asked nothing, as before.
func TestAskedOnlyListedLocallyAfterAnUpdate(t *testing.T) {
	sandbox(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	t.Setenv("LOCALCO_VENDOR", srv.URL+"/models")
	logf := filepath.Join(t.TempDir(), "localco.log")
	t.Setenv("LOCALCO_LOG", logf)
	wasOff, wasAsked := ListingOff, ListingAskedOnly
	t.Cleanup(func() { ListingOff, ListingAskedOnly = wasOff, wasAsked })
	ListingOff = nil
	ListingAskedOnly = func() []string { return []string{"localco"} }
	every := pathsEvery
	pathsEvery = 0 // every look walks: the update is seen at once
	t.Cleanup(func() { pathsEvery = every })
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"opencode-localco-auth","version":"1.0.0","type":"module","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, "index.js")
	// write is the plugin at version ver: from 2 its model takes PDFs, it
	// says it lists locally while local is true, and keeps no list (an
	// account with no folder yet: none) while empty is
	write := func(ver int, local, empty bool) {
		t.Helper()
		src := `import { appendFileSync } from "node:fs"
const VER = ` + fmt.Sprint(ver) + `
const EMPTY = ` + fmt.Sprint(empty) + `
const log = (s) => appendFileSync(process.env.LOCALCO_LOG, s + "\n")
export const Localco = async () => ({
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.localco ??= { name: "Localco", npm: "@ai-sdk/openai-compatible", api: "http://127.0.0.1:9/v1", models: { "loc-1": { name: "Loc 1" } } }
  },
  auth: {
    provider: "localco",
    methods: [{ type: "api", label: "API key" }],
    keepAlive: false,
    refreshLead: 3600e3,
    async refresh(a) { log("renewed"); return { ...a, access: "new", expires: Date.now() + 60e3 } },
  },
  provider: {
    id: "localco",
    localModels: ` + fmt.Sprint(local) + `,
    async models(p, ctx) {
      if (ctx?.local) {
        log("local")
        try { await fetch(process.env.LOCALCO_VENDOR); log("fetched") } catch {}
        if (EMPTY) return {}
      } else {
        log(ctx?.refresh ? "refresh" : "asked")
        await fetch(process.env.LOCALCO_VENDOR)
      }
      return {
        "loc-1": {
          id: "loc-1",
          providerID: "localco",
          name: "Loc 1",
          api: { id: "loc-1", url: "http://127.0.0.1:9/v1", npm: "@ai-sdk/openai-compatible" },
          status: "active",
          limit: { context: 200000, output: 64000 },
          capabilities: { reasoning: false, input: { text: true, image: true, pdf: VER >= 2 }, output: { text: true } },
        },
      }
    },
  },
})
`
		if err := os.WriteFile(index, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		// a later mtime, so the edit is seen however coarse the clock
		later := time.Now().Add(time.Duration(ver) * time.Minute)
		if err := os.Chtimes(index, later, later); err != nil {
			t.Fatal(err)
		}
	}
	logged := func(s string) int {
		b, _ := os.ReadFile(logf)
		return strings.Count(string(b), s+"\n")
	}
	listed := func() []Provider {
		t.Helper()
		Cached()
		Refreshed()
		return Cached()
	}
	pdf := func(ps []Provider) bool {
		t.Helper()
		i := slices.IndexFunc(ps, func(p Provider) bool { return p.ID == "localco" })
		if i < 0 {
			t.Fatalf("no localco in %+v", ps)
		}
		j := slices.IndexFunc(ps[i].Models, func(m Model) bool { return m.ID == "loc-1" })
		if j < 0 {
			t.Fatalf("no loc-1 in %+v", ps[i])
		}
		return slices.Contains(ps[i].Models[j].Inputs, "pdf")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	write(1, true, false)
	if _, err := Add(ctx, index); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, "localco", map[string]any{"type": "oauth", "refresh": "r", "access": "old", "expires": time.Now().Add(time.Minute).UnixMilli(), "accountId": "x@localco"}); err != nil {
		t.Fatal(err)
	}
	// signed in just now: asked as ever
	ps := listed()
	if logged("asked") == 0 || hits.Load() == 0 || pdf(ps) {
		t.Fatalf("signed in: asked %d, hits %d, pdf %v", logged("asked"), hits.Load(), pdf(ps))
	}
	checkList() // the plugin as this magpie has seen it

	// updated by another magpie (magpie plugin update in a terminal): the
	// edit is noticed, and the list made of what the plugin keeps says PDF
	write(2, true, false)
	h, asked, renewed := hits.Load(), logged("asked"), logged("renewed")
	if !checkList() {
		t.Fatal("the plugin's update wasn't noticed: the test asks nothing")
	}
	ps = listed()
	if logged("local") == 0 {
		t.Fatal("the plugin's update, its models hook wasn't told local")
	}
	if !pdf(ps) {
		t.Fatalf("the plugin's update, loc-1 takes no PDF: %+v", ps)
	}
	if n := hits.Load() - h; n != 0 || logged("fetched") != 0 {
		t.Fatalf("a local list asked the vendor %d times (fetched %d)", n, logged("fetched"))
	}
	if logged("asked") != asked || logged("refresh") != 0 {
		t.Fatalf("magpie's own listing asked the hook for the vendor's list: asked %d, was %d", logged("asked"), asked)
	}
	if n := logged("renewed") - renewed; n != 0 {
		t.Fatalf("a local list renewed the sign-in %d times", n)
	}

	// the hourly listing: local again, the vendor asked nothing
	l := logged("local")
	if ps, err := Providers(ctx); err != nil || !pdf(ps) || logged("local") == l || hits.Load() != h {
		t.Fatalf("hourly: %v, local %d → %d, hits %d → %d", err, l, logged("local"), h, hits.Load())
	}

	// a version that keeps no list (its account's folder gone): the list
	// told last stands, not an empty one
	write(3, true, true)
	l = logged("local")
	if _, err := Add(ctx, index); err != nil {
		t.Fatal(err)
	}
	ps = listed()
	if logged("local") == l {
		t.Fatal("the plugin keeping no list wasn't asked: the test asks nothing")
	}
	if !pdf(ps) {
		t.Fatalf("a local list with nothing kept, the list told last went: %+v", ps)
	}

	// updated here to a version that no longer says it lists locally:
	// asked nothing, the list told last kept
	write(4, false, false)
	l = logged("local")
	if _, err := Add(ctx, index); err != nil {
		t.Fatal(err)
	}
	ps = listed()
	if logged("local") != l || logged("asked") != asked || hits.Load() != h {
		t.Fatalf("a plugin that doesn't list locally was asked: local %d → %d, asked %d → %d", l, logged("local"), asked, logged("asked"))
	}
	if !pdf(ps) {
		t.Fatalf("a plugin asked nothing, the list told last went: %+v", ps)
	}
}
