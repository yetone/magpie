package gui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// A GET or HEAD writes nothing, so it drops nothing held (provider.Changed
// moves filememo.Gen): the page's files and icons too, not only /api's
// reads. A request that may write drops it, wherever it goes.
func TestHeldDropsOnlyForWrites(t *testing.T) {
	h := held(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		method, path string
		drops, asks  bool
	}{
		{http.MethodGet, "/", false, false},
		{http.MethodGet, "/app.js", false, false},
		{http.MethodGet, "/logos/openai.svg", false, false},
		{http.MethodHead, "/i18n.js", false, false},
		{http.MethodGet, "/api/state", false, false},
		{http.MethodGet, "/_magpie/plugin/x/index.html", false, false},
		{http.MethodPost, "/api/provider/save", true, true},
		{http.MethodPost, "/api/providers/arrange", true, true},
		{http.MethodPost, "/_magpie/plugin/x/do", true, false},
		{http.MethodDelete, "/api/provider", true, true},
		{http.MethodPost, "/api/page-away", false, false},
		{http.MethodPost, "/api/egress/check", false, false},
		{http.MethodPost, "/api/page", false, false},
	} {
		before, asked := filememo.Gen(), provider.LastAsked()
		time.Sleep(time.Microsecond)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
		if dropped := filememo.Gen() != before; dropped != c.drops {
			t.Errorf("%s %s: dropped what was held %v, want %v", c.method, c.path, dropped, c.drops)
		}
		// the user's own change, which the running Codex app's list
		// follows at once (ashh on Discord): magpie's window's writes
		// alone, not a plugin page's
		if got := !provider.LastAsked().Equal(asked); got != c.asks {
			t.Errorf("%s %s: the user's own change %v, want %v", c.method, c.path, got, c.asks)
		}
	}
}
