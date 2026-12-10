package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Discover leaves out agy-cli, which npm doesn't have, unless it is
// installed here: the community's registry.json still lists it, and its
// Install failed with npm's 404 (iGuangAI on X). agy-tui, the plugin
// magpie suggests for Antigravity, is listed to everyone.
func TestDiscoverLeavesAgyCLIToItsUsers(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":1,"plugins":[
			{"package":"@magpie-community/opencode-agy-cli-auth","name":"Antigravity (local agy CLI)","providers":["agy-cli"],"community":true},
			{"package":"@magpie-community/opencode-agy-tui-auth","name":"Antigravity (agy TUI)","providers":["agy-tui"],"community":true}
		]}`))
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_PLUGIN_MARKET", srv.URL)
	plugin.RefreshMarket()
	t.Cleanup(plugin.RefreshMarket)
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	listed := func() []string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/plugins/listings?wait=1", nil))
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var got struct {
			Listings []struct{ Package string }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range got.Listings {
			out = append(out, l.Package)
		}
		return out
	}
	if got := listed(); !slices.Equal(got, []string{"@magpie-community/opencode-agy-tui-auth"}) {
		t.Fatalf("listed without agy-cli: %q", got)
	}
	dir := settings.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugins.json"), []byte(`{"plugins":[{"spec":"@magpie-community/opencode-agy-cli-auth@0.1.224"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := listed(); len(got) != 2 {
		t.Fatalf("listed to a user of agy-cli: %q", got)
	}
}
