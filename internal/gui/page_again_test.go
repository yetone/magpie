package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What the Plugins and Usage pages read on every visit, up to 1 MB, is sent
// once while it is the same: asked with the tag of the answer the page has,
// it comes with no body, and whole once it changed.
func TestPageGoneBackToIsSentOnce(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_PLUGIN_MARKET", "off")
	now := time.Now().UTC().Truncate(time.Second)
	left := func(n int, ago time.Duration) {
		t.Helper()
		seed := fmt.Sprintf(`{"codex|a@x.com":{"5 hours":[{"at":%q,"left":%d}]}}`, now.Add(-ago).Format(time.RFC3339), n)
		if err := provider.MergeQuotaHistory([]byte(seed), now); err != nil {
			t.Fatal(err)
		}
	}
	left(90, 3*time.Hour)

	mux := http.NewServeMux()
	pluginRoutes(mux, folderOnly{})
	usageRoutes(mux, folderOnly{})
	get := func(path, had string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if had != "" {
			r.Header.Set("X-Magpie-Had", had)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	const history = "/api/usage/quotas/history?days=45"
	tags := map[string]string{}
	for _, path := range []string{"/api/plugins/listings", "/api/plugins/github?wait=1", history} {
		first := get(path, "")
		tag := first.Header().Get("X-Magpie-Tag")
		if tag == "" || first.Body.Len() == 0 {
			t.Fatalf("%s: the first answer has tag %q and %d bytes", path, tag, first.Body.Len())
		}
		tags[path] = tag
		if again := get(path, tag); again.Header().Get("X-Magpie-Same") != "1" || again.Body.Len() != 0 {
			t.Errorf("%s: asked with the answer's own tag, got same %q and %d bytes", path, again.Header().Get("X-Magpie-Same"), again.Body.Len())
		}
	}
	left(70, time.Hour)
	if w := get(history, tags[history]); w.Header().Get("X-Magpie-Same") != "" || w.Body.Len() == 0 {
		t.Errorf("a reading more: same %q and %d bytes, want the whole answer", w.Header().Get("X-Magpie-Same"), w.Body.Len())
	}
}
