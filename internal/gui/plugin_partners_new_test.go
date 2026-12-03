package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A plugin partner is new, and Plugins in the sidebar dotted for it, until
// Discover has shown it (provider.NoticePartners through /api/partner); one
// whose plugin the user has installed already is never new.
func TestPluginPartnersNewUntilShown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: "have-plugin@1.0.0"}}})
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	const feed = `{"partners":[{"id":"notes","name":"Notes Sync","plugin":"@notes/magpie-sync"},{"id":"have","name":"Have It","plugin":"have-plugin"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(feed)) }))
	t.Cleanup(srv.Close)
	t.Setenv("MAGPIE_PARTNERS", srv.URL)
	// a list of the test's own, the feed's: a fetch due now stores the same
	t.Cleanup(provider.PartnersForTest([]provider.Partner{
		{PresetDef: provider.PresetDef{ID: "notes", Name: "Notes Sync"}, Plugin: "@notes/magpie-sync"},
		{PresetDef: provider.PresetDef{ID: "have", Name: "Have It"}, Plugin: "have-plugin"},
	}))
	provider.PartnersNow(10 * time.Second)

	newOf := func() map[string]bool {
		out := map[string]bool{}
		for _, pa := range pluginPartners() {
			out[pa.ID] = pa.New
		}
		return out
	}
	if got := newOf(); len(got) != 2 || !got["notes"] || got["have"] {
		t.Fatalf("before Discover showed them: %v, want notes new, have (installed) not", got)
	}
	// Discover shows them: what the page posts
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/partner", strings.NewReader(`{"what":"shown","ids":["notes","have"]}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("/api/partner: %d %s", rec.Code, rec.Body)
	}
	if got := newOf(); got["notes"] || got["have"] {
		t.Fatalf("after Discover showed them: %v, want none new", got)
	}
	// the JSON the page reads says so under "new", and nothing when not
	j, _ := json.Marshal(pluginPartnerJSON{ID: "x", New: true})
	if string(j) != `{"id":"x","name":"","plugin":"","new":true}` {
		t.Errorf("json = %s", j)
	}
}
