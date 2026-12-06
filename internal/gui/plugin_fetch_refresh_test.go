package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// The editor's Fetch models is the user's refresh: a plugin's models hook
// is told refresh: true, or the agy-cli, agy-tui and antigravity plugins,
// which keep each account's list and ask Google again only when told,
// hand the user the list they kept. A listing magpie begins itself tells
// it nothing.
func TestPluginFetchModelsTellsRefresh(t *testing.T) {
	bun := testenv.Bun(t)
	dir := t.TempDir()
	testenv.SetHome(t, dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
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
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(t.Context(), abs); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.PluginAPIKey(t.Context(), "fakeco", 0, nil, "k-123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(t.Context()); err != nil {
		t.Fatal(err)
	}
	plugin.Refreshed()
	if n := told.Load(); n != 0 || plain.Load() == 0 {
		t.Fatalf("magpie's own listing: told refresh %d times, asked plainly %d", n, plain.Load())
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/models", strings.NewReader(`{"id":"`+provider.PluginID("fakeco")+`"}`)))
	if w.Code != 200 {
		t.Fatalf("Fetch models: %d %s", w.Code, w.Body)
	}
	if told.Load() == 0 {
		t.Fatalf("Fetch models didn't tell the models hook refresh (asked plainly %d times)", plain.Load())
	}
}
