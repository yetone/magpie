package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// DeepSeek's provider-level NativeFetch switch is offered only on DeepSeek's
// own Anthropic API (built-in DeepSeek or a custom provider at
// api.deepseek.com/anthropic; not a Chat-only provider, relay, account, or
// plugin). Off by default, preserves a CLI-set value when Save omits it, and
// saves explicit toggles cleanly.
func TestProviderSaveNativeFetch(t *testing.T) {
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
	info := func(id string) providerJSON {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		in := providerInfo(*p, nil)
		if in.NativeFetch != p.NativeFetch {
			t.Fatalf("%s: editor shown nativeFetch=%v, saved=%v", id, in.NativeFetch, p.NativeFetch)
		}
		return in
	}

	// Built-in DeepSeek: offered, off by default; CLI-set on stays on if Save omits it.
	ds, err := provider.FromPreset("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	ds.Key = "sk-ds"
	if err := provider.Save(ds); err != nil {
		t.Fatal(err)
	}
	if got := info("deepseek"); !got.TakesNativeFetch || got.NativeFetch {
		t.Fatalf("built-in DeepSeek default: takes=%v on=%v, want true/false", got.TakesNativeFetch, got.NativeFetch)
	}
	ds.NativeFetch = true
	if err := provider.Save(ds); err != nil {
		t.Fatal(err)
	}
	if got := info("deepseek"); !got.TakesNativeFetch || !got.NativeFetch {
		t.Fatalf("built-in DeepSeek set on from CLI: takes=%v on=%v", got.TakesNativeFetch, got.NativeFetch)
	}
	edit := `{"id":"deepseek","from":"deepseek","name":"DeepSeek","preset":"deepseek","key":"","chat":"` + ds.Chat + `","responses":"` + ds.Responses + `","anthropic":"` + ds.Anthropic + `","catalog":"deepseek","models":[],"headers":{}`
	post(edit + `}`)
	if !info("deepseek").NativeFetch {
		t.Fatal("a Save omitting nativeFetch turned CLI-set nativeFetch back off")
	}
	post(edit + `,"nativeFetch":false}`)
	if info("deepseek").NativeFetch {
		t.Fatal("unticked in editor, still saved on")
	}
	post(edit + `,"nativeFetch":true}`)
	if !info("deepseek").NativeFetch {
		t.Fatal("ticked in editor, still saved off")
	}

	// Custom provider on DeepSeek's own Anthropic API is offered it.
	post(`{"id":"mine","name":"Mine","key":"sk-m","anthropic":"https://api.deepseek.com/anthropic","icon":"generic","new":true,"nativeFetch":true}`)
	if got := info("mine"); !got.TakesNativeFetch || !got.NativeFetch {
		t.Fatalf("custom on api.deepseek.com/anthropic: takes=%v on=%v", got.TakesNativeFetch, got.NativeFetch)
	}

	// Chat-only DeepSeek, relays, and lookalike hosts are NOT offered it.
	post(`{"id":"chatonly","name":"ChatOnly","key":"sk-c","chat":"https://api.deepseek.com/v1","icon":"generic","new":true}`)
	post(`{"id":"relay","name":"Relay","key":"sk-r","anthropic":"https://relay.example.com/anthropic","icon":"generic","new":true}`)
	post(`{"id":"near","name":"Near","key":"sk-n","anthropic":"https://api.deepseek.com.example.com/anthropic","icon":"generic","new":true}`)
	for _, id := range []string{"chatonly", "relay", "near"} {
		if info(id).TakesNativeFetch {
			t.Errorf("%s isn't DeepSeek's own Anthropic API, yet offered native-fetch", id)
		}
	}

	// Account sign-in and plugin on api.deepseek.com/anthropic are NOT offered it.
	acct := provider.Provider{ID: "ds-acct", Anthropic: "https://api.deepseek.com/anthropic", Account: &provider.Account{Agent: "fake", User: "u"}}
	plug := provider.PluginForTest("ds-plug", "fake-plugin")
	plug.Anthropic = "https://api.deepseek.com/anthropic"
	if acct.TakesNativeFetch() || plug.TakesNativeFetch() {
		t.Errorf("account/plugin should not take nativeFetch: acct=%v plug=%v", acct.TakesNativeFetch(), plug.TakesNativeFetch())
	}
}

func TestNativeFetchI18nComplete(t *testing.T) {
	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(words)
	for _, key := range []string{
		"Web fetch in native search",
		"Off: search turns run plain web search without reading pages. On: uses DeepSeek's own web tools and Fetch API.",
	} {
		quoted := `"` + key + `":`
		if n := strings.Count(src, quoted); n != 5 {
			t.Errorf("i18n.js has %q in %d languages, want 5 (zh, zh-TW, ja, de, ko)", key, n)
		}
	}
	if !strings.Contains(src, `"Web fetch in native search": "原生搜索附带网页抓取"`) {
		t.Errorf("zh translation for Web fetch in native search must be 原生搜索附带网页抓取")
	}
}
