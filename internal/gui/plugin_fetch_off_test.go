package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// plugins#2199 (Indekkusu545): agy-cli was signed in to with no plan
// (Gemini 4 Hydrogen alone), switched off and signed out; signed in again
// with a plan while still off, it listed Hydrogen alone, and Fetch models
// said "0 models · same as last time" until it was switched on. The user's
// Fetch models asks a provider switched off as one switched on: the new
// account's list comes in, and the count is of it.
func TestPluginFetchModelsSwitchedOff(t *testing.T) {
	bun := testenv.Bun(t)
	dir := t.TempDir()
	testenv.SetHome(t, dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	t.Cleanup(plugin.Settle)
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(t.Context(), abs); err != nil {
		t.Fatal(err)
	}
	id := provider.PluginID("fakeco")
	// the account with no plan: "few" is told fake-1 alone
	if _, err := provider.PluginAPIKey(t.Context(), "fakeco", 0, nil, "few"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(t.Context()); err != nil {
		t.Fatal(err)
	}
	plugin.Refreshed()
	ids := func() []string {
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, m := range p.Available() {
			ids = append(ids, m.ID)
		}
		slices.Sort(ids)
		return ids
	}
	if got := ids(); !slices.Equal(got, []string{"fake-1"}) {
		t.Fatalf("the account with no plan lists %v, want fake-1 alone", got)
	}
	// switched off, signed out, and signed in again with the full account
	if err := provider.SetOff(id, true); err != nil {
		t.Fatal(err)
	}
	ls := provider.Logins("plugin:fakeco")
	if len(ls) != 1 {
		t.Fatalf("accounts %+v, want the one key", ls)
	}
	if err := provider.ForgetLogin("plugin:fakeco", ls[0].User); err != nil {
		t.Fatal(err)
	}
	plugin.Refreshed()
	if _, err := provider.PluginAPIKey(t.Context(), "fakeco", 0, nil, "full"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(t.Context()); err != nil {
		t.Fatal(err)
	}
	plugin.Refreshed()

	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/models", strings.NewReader(`{"id":"`+id+`"}`)))
	if w.Code != 200 {
		t.Fatalf("Fetch models: %d %s", w.Code, w.Body)
	}
	var r struct {
		Count  int `json:"count"`
		Change *struct {
			Added []string `json:"added"`
		} `json:"change"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	got := ids()
	if !slices.Contains(got, "fake-claude") || !slices.Contains(got, "fake-gemini") {
		t.Fatalf("switched off, Fetch models kept the list before: %v (answer %s)", got, w.Body)
	}
	if r.Count != len(got) {
		t.Fatalf("Fetch models said %d models, the editor lists %d: %v", r.Count, len(got), got)
	}
	if p, err := provider.Find(id); err != nil || !p.Off {
		t.Fatalf("Fetch models switched the provider on: %+v, %v", p, err)
	}
}
