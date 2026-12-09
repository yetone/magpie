package gateway

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// EKvan on Discord (Windows) had four `magpie statusline --codex` servers:
// Codex starts each MCP server once per loaded thread, and reads the shown
// thread's status line every second, which asks /v1/magpie/quotas?kept=1
// every 5 s. Every ask reckoned each window's whole (ReckonHolds, a priced
// pass over a week of the usage log: 37 ms and 3 MB on Windows for 60k
// calls) that no status line draws. A status line's ask (&holds=0) and the status
// line's text skip it; kept=1 alone, and the status line's JSON, which is
// kept=1's shape, still tell it.
func TestStatuslineAsksNoWholes(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	was := provider.ReckonHolds
	t.Cleanup(func() { provider.ReckonHolds = was })
	var reckoned atomic.Int64
	provider.ReckonHolds = func(qs []provider.SubscriptionQuota, now time.Time) []provider.SubscriptionQuota {
		reckoned.Add(1)
		return qs
	}
	h := lanGuard(New().Handler())
	for _, c := range []struct {
		path  string
		holds bool
	}{
		{"/v1/magpie/quotas?kept=1&holds=0", false},
		{StatuslinePath, false},
		{StatuslinePath + "?format=json", true},
		{"/v1/magpie/quotas?kept=1", true},
	} {
		before := reckoned.Load()
		r := httptest.NewRequest("GET", c.path, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.path, w.Code, w.Body)
		}
		if got := reckoned.Load() > before; got != c.holds {
			t.Errorf("%s reckoned the windows' wholes: %v, want %v", c.path, got, c.holds)
		}
	}
}
