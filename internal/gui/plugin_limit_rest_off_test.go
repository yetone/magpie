package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A user on X: SenseNova's plugin answers 429s that pass in a moment, and
// the editor's choice of what sets it aside (Rests) was offered for a
// provider of the user's alone. A plugin's provider is offered it now
// (takesLimitRestOff), saved as the editor saves it, kept by a Save that
// leaves it out, and set back rests as before.
func TestPluginProviderSaveLimitRestOff(t *testing.T) {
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
	if _, err := provider.PluginAPIKey(t.Context(), "fakeco", 0, nil, "k1"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(t.Context()); err != nil {
		t.Fatal(err)
	}
	id := provider.PluginID("fakeco")
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	off := func() bool {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		if !p.IsPlugin() {
			t.Fatalf("%s is no longer the plugin's: %+v", id, p)
		}
		b, _ := json.Marshal(providerInfo(*p, nil))
		var info map[string]any
		json.Unmarshal(b, &info)
		if info["takesLimitRestOff"] != true {
			t.Fatalf("the editor isn't offered the switch for the plugin's provider: takesLimitRestOff %v", info["takesLimitRestOff"])
		}
		if info["limitRestOff"] != p.LimitRestOff {
			t.Fatalf("the editor is shown %v, saved %v", info["limitRestOff"], p.LimitRestOff)
		}
		return p.LimitRestOff
	}
	edit := `{"id":"` + id + `","from":"` + id + `","name":"FakeCo","models":["fake-1"],"headers":{}`

	if off() {
		t.Fatal("signed in, already never resting")
	}
	post(edit + `,"limitRestOff":true}`)
	if !off() {
		t.Fatal("unticked, still rests")
	}
	post(edit + `}`)
	if !off() {
		t.Fatal("a Save that left it out turned rests back on")
	}
	post(edit + `,"limitRestOff":false}`)
	if off() {
		t.Fatal("ticked again, still never rests")
	}

	// the third choice, only out of quota (asterwyx on X), the same way
	post(edit + `,"limitRestOff":false,"rateRestOff":true}`)
	post(edit + `}`)
	if p, err := provider.Find(id); err != nil || p.LimitRests() != provider.LimitRestQuota || !providerInfo(*p, nil).RateRestOff {
		t.Fatalf("only out of quota, saved %+v %v", p, err)
	}
	post(edit + `,"limitRestOff":false,"rateRestOff":false}`)
	if p, err := provider.Find(id); err != nil || p.LimitRests() != provider.LimitRestBoth {
		t.Fatalf("both again, saved %+v %v", p, err)
	}

	// its own retry rules (#10287, HeavenZhi on X) are saved on the
	// plugin's provider as on one of the user's, and kept by a Save that
	// leaves them out
	post(edit + `,"retryCount":2,"retryCodes":"429","passCodes":"400"}`)
	post(edit + `}`)
	if p, err := provider.Find(id); err != nil || p.RetryCount == nil || *p.RetryCount != 2 || p.RetryCodes != "429" || p.PassCodes != "400" {
		t.Fatalf("the plugin's provider's retries: %+v %v", p, err)
	}
}
