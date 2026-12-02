package provider

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// A sign-in to a plugin's provider is offered with the models its
// account lists, not the ones listed before it, on the first read after
// it: the page's read once a sign-in is done (/api/providers?wait=1,
// FetchNew) waits for the plugins' listing the sign-in began. It
// skipped them, as plugin-providers.json was there from the listing
// before the sign-in, and every look served that list, the plugin's
// defaults, until a page read again after the listing was in (#8562,
// wcqqq1214: Qoder's fallback list on the first open of the model
// picker after its device sign-in). The models hook answers late for the
// signed-in account, so the old code's read is before it. Red on the old
// code: the models were [fb-1].
func TestFirstReadAfterPluginSignInHasTheAccountsModels(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	spec := filepath.Join(t.TempDir(), "plugin.mjs")
	js := `export default async () => ({
  config(c) { c.provider ??= {}; c.provider.freshco = { name: "FreshCo", models: { "fb-1": { name: "Fallback One" } } } },
  auth: { provider: "freshco", methods: [{ type: "api", label: "API key" }] },
  provider: { id: "freshco", models: async (p, { auth }) => {
    if (!auth?.key) return p.models
    await new Promise((r) => setTimeout(r, 400))
    return { "live-1": { name: "Live One" }, "live-2": { name: "Live Two" } }
  } },
})
`
	if err := os.WriteFile(spec, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Add(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	plugin.Refreshed()
	plugin.Told()
	models := func() []string {
		pp, ok := PluginOf(PluginID("freshco"))
		if !ok {
			t.Fatal("freshco is not listed")
		}
		var ids []string
		for _, m := range pp.Models {
			ids = append(ids, m.ID)
		}
		slices.Sort(ids)
		return ids
	}
	if got := models(); !slices.Equal(got, []string{"fb-1"}) {
		t.Fatalf("before the sign-in the models are %v, want the plugin's defaults [fb-1]", got)
	}

	if _, err := PluginAPIKey(ctx, "freshco", 0, nil, "sk-fresh-123456789"); err != nil {
		t.Fatal(err)
	}
	// the page is told the list is on its way, and reads again
	if !PluginListsComing() {
		t.Fatal("while the plugins are listed again after the sign-in, the page isn't told the models are coming")
	}
	FetchNew(time.Minute) // as /api/providers?wait=1 after a sign-in
	if got := models(); !slices.Equal(got, []string{"live-1", "live-2"}) {
		t.Fatalf("the first read after the sign-in has the models %v, want the account's [live-1 live-2]", got)
	}
	if PluginListsComing() {
		t.Fatal("the account's models are in, and the page is still told they are coming")
	}
}
