package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// zoecats (Discord, 10-25): never resting for a limit, "Never" under the
// editor's Rests, is saved on a provider of the user's, opens as saved,
// and is kept by a Save that leaves it out.
func TestProviderSaveLimitRestOff(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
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
		p, err := provider.Find("agg")
		if err != nil {
			t.Fatal(err)
		}
		if info := providerInfo(*p, nil); info.LimitRestOff != p.LimitRestOff {
			t.Fatalf("the editor is shown %v, saved %v", info.LimitRestOff, p.LimitRestOff)
		}
		return p.LimitRestOff
	}
	const edit = `{"id":"agg","from":"agg","name":"Aggregator","chat":"http://127.0.0.1:8317/v1","icon":"generic","models":[],"headers":{}`

	post(`{"id":"agg","name":"Aggregator","key":"sk-a","chat":"http://127.0.0.1:8317/v1","icon":"generic","new":true}`)
	if off() {
		t.Fatal("added without it, saved never resting")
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
	post(`{"id":"agg2","name":"Aggregator 2","key":"sk-b","chat":"http://127.0.0.1:8318/v1","icon":"generic","new":true,"limitRestOff":true}`)
	if p, _ := provider.Find("agg2"); p == nil || !p.LimitRestOff {
		t.Fatal("added unticked, saved resting")
	}
}

// #1421 (LoneFireBlossom): the editor's "Longest rest for a limit" and "Ask
// again in place" are saved on a provider of the user's, shown as saved,
// and kept by a Save that leaves them out (a page from before them).
func TestProviderSaveLimitRestCapAndRetryInPlace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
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
	saved := func() (int, bool) {
		t.Helper()
		p, err := provider.Find("agg")
		if err != nil {
			t.Fatal(err)
		}
		if info := providerInfo(*p, nil); info.LimitRestCap != p.LimitRestCap || info.RetryInPlaceOff != p.RetryInPlaceOff {
			t.Fatalf("the editor is shown %d %v, saved %d %v", info.LimitRestCap, info.RetryInPlaceOff, p.LimitRestCap, p.RetryInPlaceOff)
		}
		return p.LimitRestCap, p.RetryInPlaceOff
	}
	const edit = `{"id":"agg","from":"agg","name":"Aggregator","chat":"http://127.0.0.1:8317/v1","icon":"generic","models":[],"headers":{}`

	post(`{"id":"agg","name":"Aggregator","key":"sk-a","chat":"http://127.0.0.1:8317/v1","icon":"generic","new":true}`)
	if c, off := saved(); c != 0 || off {
		t.Fatalf("added without them, saved cap %d, retry in place off %v", c, off)
	}
	post(edit + `,"limitRestCap":30,"retryInPlaceOff":true}`)
	if c, off := saved(); c != 30 || !off {
		t.Fatalf("set, saved cap %d, retry in place off %v", c, off)
	}
	post(edit + `}`)
	if c, off := saved(); c != 30 || !off {
		t.Fatalf("a Save that left them out saved cap %d, retry in place off %v", c, off)
	}
	post(edit + `,"limitRestCap":0,"retryInPlaceOff":false}`)
	if c, off := saved(); c != 0 || off {
		t.Fatalf("set back, saved cap %d, retry in place off %v", c, off)
	}
}

// asterwyx on X: "Only out of quota" under the editor's Rests is saved on a
// provider of the user's, opens as saved, and is kept by a Save that
// leaves it out, a page from before it included, which sends limitRestOff
// alone. Its "Never" stands over it.
func TestProviderSaveRateRestOff(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	const edit = `{"id":"agg","from":"agg","name":"Aggregator","chat":"http://127.0.0.1:8317/v1","icon":"generic","models":[],"headers":{}`
	for _, x := range []struct{ name, body, id, want string }{
		{"added without it", `{"id":"agg","name":"Aggregator","key":"sk-a","chat":"http://127.0.0.1:8317/v1","icon":"generic","new":true}`, "agg", provider.LimitRestBoth},
		{"only out of quota", edit + `,"limitRestOff":false,"rateRestOff":true}`, "agg", provider.LimitRestQuota},
		{"a Save without either", edit + `}`, "agg", provider.LimitRestQuota},
		{"an older page's, not touched", edit + `,"limitRestOff":false}`, "agg", provider.LimitRestQuota},
		{"an older page's, unticked", edit + `,"limitRestOff":true}`, "agg", provider.LimitRestNever},
		{"never", edit + `,"limitRestOff":true,"rateRestOff":false}`, "agg", provider.LimitRestNever},
		{"only out of quota again", edit + `,"limitRestOff":false,"rateRestOff":true}`, "agg", provider.LimitRestQuota},
		{"both again", edit + `,"limitRestOff":false,"rateRestOff":false}`, "agg", provider.LimitRestBoth},
		{"added with it", `{"id":"agg2","name":"Aggregator 2","key":"sk-b","chat":"http://127.0.0.1:8318/v1","icon":"generic","new":true,"rateRestOff":true}`, "agg2", provider.LimitRestQuota},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(x.body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", x.name, w.Code, w.Body)
		}
		p, err := provider.Find(x.id)
		if err != nil {
			t.Fatal(err)
		}
		if p.LimitRests() != x.want {
			t.Fatalf("%s: rests %s, want %s", x.name, p.LimitRests(), x.want)
		}
		if info := providerInfo(*p, nil); info.RateRestOff != p.RateRestOff || info.LimitRestOff != p.LimitRestOff {
			t.Fatalf("%s: the editor is shown %v %v, saved %v %v", x.name, info.LimitRestOff, info.RateRestOff, p.LimitRestOff, p.RateRestOff)
		}
	}
}

// An editor's Save of a preset's or a signed-in account's provider sends no
// choice of what it rests for, as those editors have none: one set by
// hand in providers.json stays (a plugin's is
// TestPluginProviderSaveLimitRestOff).
func TestSaveKeepsRateRestOffForEveryKind(t *testing.T) {
	home := sandboxHome(t)
	codexSignIn(t, home)
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	ds, err := provider.FromPreset("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	ds.Key, ds.RateRestOff = "sk-ds", true
	if err := provider.Save(ds); err != nil {
		t.Fatal(err)
	}
	cx, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	q := *cx
	q.RateRestOff = true
	if err := provider.Save(q); err != nil {
		t.Fatal(err)
	}
	for id, body := range map[string]string{
		"deepseek": `{"id":"deepseek","from":"deepseek","name":"DeepSeek","preset":"deepseek","key":"","chat":"` + ds.Chat + `","models":[],"headers":{},"proxy":""}`,
		"codex":    `{"id":"codex","models":[],"noModels":false,"unlisted":false,"fallback":[],"proxy":"","accountProxies":{},"priceRate":0.8,"modelPrefs":{}}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
		if p, err := provider.Find(id); err != nil || !p.RestsOnlySpent() {
			t.Errorf("%s: a Save lost it: %+v %v", id, p, err)
		}
	}
}
