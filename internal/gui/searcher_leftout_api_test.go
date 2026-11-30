package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's provider whose sign-in a search API on the list searches
// with (agy-cli, its agy) isn't named among the providers left out of
// Settings › Models › Web search's searcher picker: its search works, as
// that API, and the row read as if it couldn't search (Kayphoon on
// Discord). It is still left out while that API isn't on the list, or is
// switched off there.
func TestSearchAPISignInNotLeftOut(t *testing.T) {
	bun := testenv.Bun(t)
	dir := t.TempDir()
	testenv.SetHome(t, dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	t.Cleanup(plugin.Settle)
	// a plugin of agy-cli's id and search hook, as the real one's: no
	// model of its own searches by itself
	pdir := filepath.Join(t.TempDir(), "agy-cli")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	js := `export default async () => ({
  auth: { provider: "agy-cli", methods: [{ type: "api", label: "agy" }] },
  search: {
    agy: { name: "Antigravity (agy)", auth: "agy-cli", async execute({ query }) {
      return [{ title: "agy", url: "https://agy.invalid/" + query, text: "found" }]
    } },
  },
})
`
	if err := os.WriteFile(filepath.Join(pdir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := plugin.Add(ctx, pdir); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour).UnixMilli()
	if _, err := plugin.Import(ctx, "agy-cli", map[string]any{"type": "oauth", "access": "acc", "refresh": "r", "expires": later, "accountId": "k@agy"}); err != nil {
		t.Fatal(err)
	}
	const agy = "agy-cli:agy"
	v, ok := provider.SearchVendorOf(agy)
	if !ok {
		t.Fatalf("no %s in %+v", agy, provider.AllSearchVendors())
	}
	name, p := provider.SearchSignIn(v)
	if p == nil {
		t.Fatalf("agy-cli not signed in (%q)", name)
	}
	leftOut := func() bool {
		t.Helper()
		var s settingsJSON
		searchState(&s)
		if slices.ContainsFunc(s.SearchChoices, func(c searchChoiceJSON) bool { return c.ID == p.ID }) {
			t.Fatalf("%s offered as a searcher: %+v", p.ID, s.SearchChoices)
		}
		return slices.Contains(s.SearchLeftOut, p.Name)
	}
	if !leftOut() {
		t.Fatalf("%q not left out with agy off the search list", p.Name)
	}
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: agy}); err != nil {
		t.Fatal(err)
	}
	if leftOut() {
		t.Errorf("%q left out while %s is on the search list", p.Name, agy)
	}
	if err := provider.SwitchSearchAPI(agy, false); err != nil {
		t.Fatal(err)
	}
	if !leftOut() {
		t.Errorf("%q not left out with %s switched off", p.Name, agy)
	}
}
