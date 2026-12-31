package gateway

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// A plugin whose installed version has a hole (plugin.Unsafe) is sent
// nothing. The request is answered 503 with why, a routing group goes on to
// its next member, another plugin's included, and no account rests: the
// vendor was never asked.
func TestPluginWithAHoleFailsOver(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)

	var asked atomic.Int32
	testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		asked.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"from plugin"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))

	// the fake plugin twice: under the package with the hole, and by its path
	fake, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	code, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	const id = `process.env.FAKE_ID || "fakeco"`
	if strings.Count(string(code), id) != 1 {
		t.Fatalf("the fake plugin no longer names its provider as %s", id)
	}
	dir := plugin.Target(provider.AgyTUIPackage)
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(v string) {
		t.Helper()
		put(filepath.Join(dir, "package.json"), `{"name":"`+provider.AgyTUIPackage+`","version":"`+v+`","main":"index.js"}`)
	}
	put(filepath.Join(dir, "index.js"), strings.Replace(string(code), id, `"agy-tui"`, 1))
	at("0.1.117")
	list, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: provider.AgyTUIPackage + "@latest"}, {Spec: fake}}})
	put(filepath.Join(settings.Dir(), "plugins.json"), string(list))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"agy-tui", "fakeco"} {
		st, err := provider.StartPluginSignIn(id, 1, map[string]string{"where": "work", "team": "a"})
		if err != nil {
			t.Fatal(id, err)
		}
		if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
			t.Fatal(id, err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"agy-tui/fake-1", "fakeco/fake-1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}

	s := New()
	ask := func(path, model string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"`+model+`","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))
		req.RemoteAddr = "127.0.0.1:50000"
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := ask("/v1/chat/completions", "agy-tui/fake-1"); code != http.StatusServiceUnavailable || !strings.Contains(body, plugin.UnsafeWords) {
		t.Fatalf("the model of a plugin with a hole: %d %s, want 503 and why", code, body)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("the plugin with the hole was sent %d requests", n)
	}
	if code, body := ask("/v1/chat/completions", "group/mixed"); code != 200 || !strings.Contains(body, "from plugin") {
		t.Fatalf("the group with a member whose plugin has a hole: %d %s", code, body)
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
		if tr := rt.Tries[0]; tr.Status != http.StatusServiceUnavailable || tr.Fail != failUnsafe || tr.Rest != nil {
			t.Errorf("route %d: the plugin's try %d %q, rest %+v, want 503 %q and no rest", i, tr.Status, tr.Fail, tr.Rest, failUnsafe)
		}
	}
	p, err := provider.Find("agy-tui")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range s.candidates(*p, "fake-1", provider.Chat) {
		if r, resting := restingOf(c); resting {
			t.Errorf("%s rests for its plugin's hole: %+v", c.rest, r)
		}
		if _, _, over := overloadHeld([]candidate{c}); over {
			t.Errorf("%s held as overloaded for its plugin's hole", c.rest)
		}
	}

	// updated, it answers again at once
	at("0.1.118")
	plugin.Restart()
	if code, body := ask("/v1/chat/completions", "agy-tui/fake-1"); code != 200 || !strings.Contains(body, "from plugin") {
		t.Fatalf("the plugin's model once updated: %d %s", code, body)
	}
}

// count_tokens refused for a plugin's hole answers 503 with why, and rests
// nobody.
func TestPluginWithAHoleCountTokens(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "plugct", Name: "plugct", Key: "k", Anthropic: "https://plugct.example", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: capacityRT(func(r *http.Request) (*http.Response, error) {
		return nil, &plugin.UnsafeError{Package: provider.AgyTUIPackage, Version: "0.1.117", From: "0.1.118"}
	})}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens", strings.NewReader(`{"model":"plugct/m1","messages":[{"role":"user","content":"hi"}]}`)))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), plugin.UnsafeWords) {
		t.Fatalf("count_tokens = %d %s, want 503 and why", w.Code, w.Body.String())
	}
	p, _ := provider.Find("plugct")
	if r, resting := restingOf(candidate{p: *p, model: "m1", rest: p.ID}); resting {
		t.Fatalf("count_tokens rested the provider for its plugin's hole: %+v", r)
	}
}

// Past a host that takes no plugin's call, only a direct candidate may
// answer; past one plugin's hole, or one that isn't loaded, any but that
// plugin's own.
func TestPastHost(t *testing.T) {
	of := func(id string) candidate { return candidate{p: provider.PluginForTest(id, id), model: "m1"} }
	direct := candidate{p: provider.Provider{ID: "direct", Name: "Direct", Responses: "https://direct.example/v1"}, model: "m1"}
	c := of("plug-a")
	left := []candidate{of("plug-a"), of("plug-b"), direct}
	for why, want := range map[string]string{failUnsafe: "plug-b direct", failNotLoaded: "plug-b direct", failRuntime: "direct", failStuck: "direct", failLocalCapacity: "direct", "": "direct"} {
		var ids []string
		for _, c := range pastHost(why, left, &c) {
			ids = append(ids, c.p.ID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("past %q: %s, want %s", why, got, want)
		}
	}
}
