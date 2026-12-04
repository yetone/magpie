package gui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Read pages with (Settings › Models › Web search; iwinux on Discord) is
// set on its own: a search API on the list that a plugin gives and that
// reads pages can be picked, and magpie's own fetch ("") put back; one
// that doesn't read, isn't on the list or isn't known is refused with
// nothing written. The vendors sent to the page say which read, and a
// save of the whole page keeps the choice.
func TestSettingsPageReaderSetOnItsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	const spec = "@acme/opencode-crawl-search@1.0.0"
	for name, body := range map[string]string{
		"plugins.json":         `{"plugins":[{"spec":"` + spec + `"}]}`,
		"plugin-searches.json": `{"` + spec + `":[{"id":"crawl","name":"Crawl","reads":true},{"id":"plain","name":"Plain"},{"id":"unadded","name":"Unadded","reads":true}]}`,
	} {
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []string{"crawl-search:crawl", "crawl-search:plain"} {
		if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: v, Key: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	h := Handler(nil, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec
	}
	rec := post("/api/settings/page-reader", `{"vendor":"crawl-search:crawl"}`)
	if rec.Code != http.StatusOK || settings.Load().PageReader != "crawl-search:crawl" {
		t.Fatalf("page-reader didn't set it: %d %s", rec.Code, rec.Body)
	}
	if b := rec.Body.String(); !strings.Contains(b, `"pageReader":"crawl-search:crawl"`) ||
		!strings.Contains(b, `"id":"crawl-search:crawl","name":"Crawl"`) || !strings.Contains(b, `"reads":true`) {
		t.Errorf("the state sent back doesn't say it: %s", b)
	}
	if rec := post("/api/settings", `{"theme":"dark"}`); rec.Code != http.StatusOK || settings.Load().PageReader != "crawl-search:crawl" {
		t.Fatalf("a save of the page dropped pageReader: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{`{"vendor":"crawl-search:plain"}`, `{"vendor":"crawl-search:unadded"}`, `{"vendor":"tavily"}`, `{"vendor":"nobody:none"}`} {
		if rec := post("/api/settings/page-reader", bad); rec.Code == http.StatusOK || settings.Load().PageReader != "crawl-search:crawl" {
			t.Errorf("%s: %d, reader now %q", bad, rec.Code, settings.Load().PageReader)
		}
	}
	if rec := post("/api/settings/page-reader", `{"vendor":""}`); rec.Code != http.StatusOK || settings.Load().PageReader != "" {
		t.Fatalf("magpie's own fetch wasn't put back: %d %s", rec.Code, rec.Body)
	}
}
