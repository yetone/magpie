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

// A provider whose plugin failed to load is asked nothing, nor is the
// address the plugin's config names, where the conversation went (#11746).
// The request is answered 503 with why, a routing group goes on to its next
// member, another plugin's included, no account rests, and the plugin
// answers again once it loads.
func TestPluginNotLoadedFailsOver(t *testing.T) {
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
	// the address the plugins' configs name, which their fetch never asks
	var strayed atomic.Value
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		strayed.Store(r.URL.Path + " " + string(b))
		http.Error(w, "not here", http.StatusNotFound)
	}))
	t.Cleanup(api.Close)
	t.Setenv("FAKE_API", api.URL+"/v1")

	// the fake plugin twice, from two folders: goneco's and fakeco's
	fake, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	code, err := os.ReadFile(fake)
	if err != nil {
		t.Fatal(err)
	}
	const id = `process.env.FAKE_ID || "fakeco"`
	if strings.Count(string(code), id) != 1 {
		t.Fatalf("the fake plugin no longer names its provider as %s", id)
	}
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	good := strings.Replace(string(code), id, `"goneco"`, 1)
	put(filepath.Join(dir, "package.json"), `{"name":"gone-plugin","version":"1.0.0","main":"index.js"}`)
	put(filepath.Join(dir, "index.js"), good)
	list, _ := json.Marshal(plugin.List{Plugins: []plugin.Entry{{Spec: dir}, {Spec: fake}}})
	put(filepath.Join(settings.Dir(), "plugins.json"), string(list))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"goneco", "fakeco"} {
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
	if err := provider.SaveGroup(provider.Group{Name: "Mixed", Members: []string{"goneco/fake-1", "fakeco/fake-1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}

	s := New()
	ask := func(path, model string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"`+model+`","max_tokens":64,"messages":[{"role":"user","content":"private words"}]}`))
		req.RemoteAddr = "127.0.0.1:50000"
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := ask("/v1/chat/completions", "goneco/fake-1"); code != 200 || !strings.Contains(body, "from plugin") {
		t.Fatalf("the plugin loaded: %d %s", code, body)
	}
	s.trace.mu.Lock()
	before := len(s.trace.routes)
	s.trace.mu.Unlock()
	was := asked.Load()

	put(filepath.Join(dir, "index.js"), `throw new Error("no good today")`)
	plugin.Restart()
	// on the plugin's own wire, on one it is translated to, and its count
	for _, c := range []struct{ path, model string }{
		{"/v1/chat/completions", "goneco/fake-1"},
		{"/v1/messages", "goneco/fake-1"},
		{"/v1/messages", "goneco/fake-claude"},
		{"/v1/messages/count_tokens", "goneco/fake-claude"},
	} {
		code, body := ask(c.path, c.model)
		counts := strings.HasSuffix(c.path, "count_tokens") && code == 200 // magpie's own estimate
		if !counts && (code != http.StatusServiceUnavailable || !strings.Contains(body, plugin.NotLoadedWords) || !strings.Contains(body, "gone-plugin")) {
			t.Errorf("%s %s, its plugin not loaded: %d %s, want 503 and why", c.path, c.model, code, body)
		}
		if got := strayed.Swap(""); got != nil && got != "" {
			t.Errorf("%s %s: the address its plugin's config names was sent %q", c.path, c.model, got)
		}
	}
	if n := asked.Load() - was; n != 0 {
		t.Fatalf("the plugin that didn't load was sent %d requests", n)
	}
	if code, body := ask("/v1/chat/completions", "group/mixed"); code != 200 || !strings.Contains(body, "from plugin") {
		t.Fatalf("the group with a member whose plugin isn't loaded: %d %s", code, body)
	}

	s.trace.mu.Lock()
	routes := append([]*Route(nil), s.trace.routes[before:]...)
	s.trace.mu.Unlock()
	if len(routes) < 2 {
		t.Fatalf("%d routes, want one per request", len(routes))
	}
	for _, rt := range []*Route{routes[0], routes[len(routes)-1]} {
		if len(rt.Tries) == 0 {
			t.Fatalf("a route without tries: %+v", rt)
		}
		if tr := rt.Tries[0]; tr.Status != http.StatusServiceUnavailable || tr.Fail != failNotLoaded || tr.Rest != nil {
			t.Errorf("the plugin's try %d %q, rest %+v, want 503 %q and no rest", tr.Status, tr.Fail, tr.Rest, failNotLoaded)
		}
	}
	if n := len(routes[0].Tries); n != 1 {
		t.Errorf("the plugin's own model took %d tries, want 1", n)
	}
	if n := len(routes[len(routes)-1].Tries); n != 2 {
		t.Errorf("the group took %d tries, want 2", n)
	}
	p, err := provider.Find("goneco")
	if err != nil {
		t.Fatal(err)
	}
	cs := s.candidates(*p, "fake-1", provider.Chat)
	if len(cs) == 0 {
		t.Fatal("the plugin's provider has no candidate")
	}
	for _, c := range cs {
		if r, resting := restingOf(c); resting {
			t.Errorf("%s rests for its plugin: %+v", c.rest, r)
		}
		if _, _, over := overloadHeld([]candidate{c}); over {
			t.Errorf("%s held as overloaded for its plugin", c.rest)
		}
	}

	put(filepath.Join(dir, "index.js"), good)
	plugin.Restart()
	if code, body := ask("/v1/chat/completions", "goneco/fake-1"); code != 200 || !strings.Contains(body, "from plugin") {
		t.Fatalf("the plugin's model once it loads: %d %s", code, body)
	}
}
