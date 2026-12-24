package plugin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// #2803: the user's fetch of one plugin provider asks it alone, so what it
// told is one row. An invalidation that came meanwhile (another sign-in,
// the provider's own renewal) leaves the rest as it is now: the row goes
// over the list kept now, nothing else of the answer does, and the listing
// that is due stays due.
func TestAskedRowKeptOverANewerInvalidation(t *testing.T) {
	refreshSandbox(t, func(context.Context, uint64) error { return nil })
	defer ListInBackground(ListInBackground(false))
	row := func(id, spec string, quiet bool, models ...string) Provider {
		p := Provider{ID: id, Spec: spec, Name: id, Quiet: quiet}
		for _, m := range models {
			p.Models = append(p.Models, Model{ID: m, Name: m})
		}
		return p
	}
	kept := func() string {
		provMu.Lock()
		defer provMu.Unlock()
		var out []string
		for _, p := range provCache {
			out = append(out, fmt.Sprint(p.ID, modelIDs(p.Models)))
		}
		return fmt.Sprint(out)
	}
	spec := refreshAbsPath(t, "testdata/fake/index.js")
	UseCached([]Provider{row("one", spec, false, "one-1"), row("two", spec, false, "two-1"), row("moved", spec, false, "moved-1")})
	at := epoch()
	// what is newer than the ask: "two" lists another model, and another
	// plugin serves "moved"
	forgetProvidersBy(true)
	provMu.Lock()
	provCache = []Provider{row("one", spec, false, "one-1"), row("two", spec, false, "two-1", "two-2"), row("moved", "other", false, "other-1")}
	provMu.Unlock()
	answer := []Provider{row("one", spec, false, "one-1", "one-2"), row("two", spec, true), row("moved", spec, false, "moved-2"), row("gone", spec, true)}
	publishProviders(answer, &at, []string{"one", "moved"})
	if got, want := kept(), "[one[one-1 one-2] two[two-1 two-2] moved[other-1]]"; got != want {
		t.Fatalf("kept %s, want %s", got, want)
	}
	if Answered() {
		t.Fatal("the listing that was due is taken as answered")
	}
	// a listing of every plugin that a newer invalidation outran is
	// still dropped
	publishProviders([]Provider{row("one", spec, false, "old")}, &at, nil)
	if got := kept(); got != "[one[one-1 one-2] two[two-1 two-2] moved[other-1]]" {
		t.Fatalf("an old listing went over it: %s", got)
	}
}

// A provider whose last list failed, fetched by the user: its models hook
// renews the sign-in and saves it as it is asked, which is told as a
// newer invalidation (savedAgain), and the list it then told is the one
// the user asked for. In `magpie sync` no listing comes after to give it.
func TestUserFetchKeptThroughItsOwnSave(t *testing.T) {
	sandbox(t)
	defer ListInBackground(ListInBackground(false)) // as in magpie sync
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	down := filepath.Join(dir, "down")
	spec := filepath.Join(dir, "plugin.mjs")
	js := fmt.Sprintf(`import { existsSync } from "node:fs"
export default async ({ client }) => ({
  config(c) { c.provider ??= {}; c.provider.saver = { name: "Saver", models: { "s-1": { name: "S One" } } } },
  auth: { provider: "saver", methods: [{ type: "api", label: "API key" }] },
  provider: { id: "saver", models: async (p) => {
    if (existsSync(%s)) throw new Error("401: sign in again")
    await client.auth.set({ path: { id: "saver" }, body: { type: "api", key: "sk-saver-123456789", renewed: true } })
    return { ...p.models, "s-2": { ...p.models["s-1"], id: "s-2", name: "S Two" } }
  } },
})
`, strconv.Quote(down))
	for path, b := range map[string]string{
		spec:       js,
		down:       "",
		AuthPath(): `{"saver":{"type":"api","key":"sk-saver-123456789"}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	refreshWriteList(t, spec)
	UseCached(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if !listFailed("saver", "saver") {
		t.Fatalf("the first list didn't fail: the test proves nothing (%+v)", Cached())
	}
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	at := epoch()
	if _, err := ProvidersAsking(UserRefresh(ctx), "saver"); err != nil {
		t.Fatal(err)
	}
	if epoch() == at {
		t.Fatal("the hook's save told nothing: the test proves nothing")
	}
	for _, p := range Cached() {
		if p.ID == "saver" && slices.Contains(modelIDs(p.Models), "s-2") && !p.FellBack && p.ListError == "" {
			return
		}
	}
	t.Fatalf("the list the user fetched is lost: %+v", Cached())
}
