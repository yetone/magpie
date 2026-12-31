package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// A request that waits on the plugin host when another plugin takes its one
// thread for good fails once magpie has ended that host: a 503 saying so,
// its account not set aside, no other plugin asked the same, and a group's
// member that needs no plugin answers. The next request is served by a new
// host.
func TestPluginHostStuckFailsOver(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Cleanup(plugin.StuckSoonForTest(time.Second))
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	came := make(chan struct{}, 8)
	var held atomic.Bool
	held.Store(true)
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		if held.Load() {
			came <- struct{}{}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"from plugin"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(up.Close)
	t.Setenv("FAKE_BASE", up.URL)
	spin := filepath.Join(t.TempDir(), "spin")
	t.Setenv("STUCK_SPIN", spin)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, at := range []string{"../plugin/testdata/fake/index.js", "../plugin/testdata/stuck/index.js"} {
		abs, err := filepath.Abs(at)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plugin.Add(ctx, abs); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.APIKey(ctx, "stuckco", 0, nil, "k-stuckco", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	st, err := provider.StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	other := &keyed{}
	serveOn(t, "other", "ko", []string{"m"}, other)
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"fakeco/fake-1", "other/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}

	s := New()
	type reply struct {
		code int
		body string
	}
	ask := func(model string) reply {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hello"}]}`)))
		return reply{rec.Code, rec.Body.String()}
	}
	// stuck asks model and, once the vendor has the request, has the other
	// plugin take the thread
	stuck := func(model string) reply {
		t.Helper()
		got := make(chan reply, 1)
		go func() { got <- ask(model) }()
		select {
		case <-came:
		case r := <-got:
			t.Fatalf("%s answered before the vendor was asked: %+v", model, r)
		case <-ctx.Done():
			t.Fatalf("%s never reached the vendor", model)
		}
		if err := os.WriteFile(spin, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		uctx, done := context.WithTimeout(ctx, 30*time.Second)
		defer done()
		plugin.AccountUsage(uctx, "stuckco", "")
		select {
		case r := <-got:
			return r
		case <-time.After(30 * time.Second):
			t.Fatalf("%s still waits on a plugin host that is held", model)
			return reply{}
		}
	}
	if r := stuck("fakeco/fake-1"); r.code != http.StatusServiceUnavailable || !strings.Contains(r.body, plugin.ErrHostStuck.Error()) {
		t.Errorf("the plugin's model: %d %s, want 503 and why", r.code, r.body)
	}
	if r := stuck("group/mixed"); r.code != 200 || !strings.Contains(r.body, "from ko") {
		t.Errorf("the group with a member that needs no plugin: %d %s", r.code, r.body)
	}
	s.trace.mu.Lock()
	routes := append([]*Route(nil), s.trace.routes...)
	s.trace.mu.Unlock()
	if len(routes) != 2 {
		t.Fatalf("%d routes, want 2", len(routes))
	}
	for i, tries := range []int{1, 2} {
		rt := routes[i]
		if len(rt.Tries) != tries {
			t.Fatalf("route %d: tries %+v, want %d", i, rt.Tries, tries)
		}
		if tr := rt.Tries[0]; tr.Status != http.StatusServiceUnavailable || tr.Fail != failStuck || tr.Rest != nil {
			t.Errorf("route %d: the plugin's try %d %q, rest %+v, want 503 %q and no rest", i, tr.Status, tr.Fail, tr.Rest, failStuck)
		}
	}
	held.Store(false)
	if r := ask("fakeco/fake-1"); r.code != 200 || !strings.Contains(r.body, "from plugin") {
		t.Errorf("the plugin's model on the new host: %d %s", r.code, r.body)
	}
}
