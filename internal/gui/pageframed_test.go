package gui

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// What a frame-ancestors lets frame a service's document on
// http://127.0.0.1:3492, for each of magpie's windows: `*` takes network
// schemes only, so the desktop window on wails://localhost is kept out of
// window-warmup 0.1.10's and page-usage-board 0.2.1's pages (maohy915 on
// X), and in by the plugins that name it.
func TestFrameAncestorsAllow(t *testing.T) {
	self, _ := url.Parse("http://127.0.0.1:3492")
	mac, _ := url.Parse("wails://localhost")
	win, _ := url.Parse("http://wails.localhost")
	web, _ := url.Parse("http://127.0.0.1:3425")
	for _, c := range []struct {
		policies      []string
		mac, win, web bool
		saysAncestors bool
	}{
		// window-warmup 0.1.10
		{[]string{"default-src 'self' http://127.0.0.1:3492; connect-src 'self' http: https:; frame-ancestors *"}, false, true, true, true},
		// window-warmup 0.1.11, page-usage-board 0.2.2
		{[]string{"default-src 'self'; frame-ancestors * wails:"}, true, true, true, true},
		// company-guard's receipt page
		{[]string{"sandbox allow-scripts; default-src 'none'; frame-ancestors 'self' wails://localhost"}, true, false, false, true},
		// atomcode
		{[]string{"frame-ancestors 'self' wails://localhost http://wails.localhost"}, true, true, false, true},
		// agent-console
		{[]string{"frame-ancestors 'self' http://127.0.0.1:* http://localhost:* http://[::1]:* http://wails.localhost wails:"}, true, true, true, true},
		// ua-switcher's root, a page it serves embedded elsewhere
		{[]string{"default-src 'self'; frame-ancestors 'none'"}, false, false, false, true},
		{[]string{"frame-ancestors 'self'"}, false, false, false, true},
		{[]string{"frame-ancestors http://127.0.0.1:3425"}, false, false, true, true},
		{[]string{"frame-ancestors *.localhost"}, false, true, false, true},
		{[]string{"frame-ancestors https:"}, false, false, false, true},
		{[]string{"frame-ancestors http:"}, false, true, true, true},
		// every policy has to let it in
		{[]string{"frame-ancestors * wails:", "frame-ancestors *"}, false, true, true, true},
		{[]string{"frame-ancestors * wails:, frame-ancestors 'self'"}, false, false, false, true},
		{[]string{"FRAME-ANCESTORS WAILS:"}, true, false, false, true},
		// nothing said: anyone may
		{[]string{"default-src 'self'"}, true, true, true, false},
		{nil, true, true, true, false},
	} {
		for _, w := range []struct {
			u    *url.URL
			want bool
		}{{mac, c.mac}, {win, c.win}, {web, c.web}} {
			got, said := frameAncestorsAllow(c.policies, w.u, self)
			if got != w.want || said != c.saysAncestors {
				t.Errorf("%q from %s: allowed %v, said %v; want %v, %v", c.policies, w.u, got, said, w.want, c.saysAncestors)
			}
		}
	}
}

// A page whose service keeps the desktop window out of its frame says so
// (pluginpages.js framedCheck breaks the page with it), where it stayed
// blank; one that lets the window in, that refuses every frame, or whose
// service is down says nothing. A browser's page, whose service is
// proxied, and Windows' window aren't asked about.
func TestPluginPageFramedRefusal(t *testing.T) {
	var mu sync.Mutex
	policy := ""
	svc := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		p := policy
		mu.Unlock()
		if p != "" {
			rw.Header().Set("Content-Security-Policy", p)
		}
		rw.Header().Set("Content-Type", "text/html")
		rw.Write([]byte("<!doctype html><title>warmup</title>"))
	}))
	t.Cleanup(svc.Close)
	_, port, _ := net.SplitHostPort(svc.Listener.Addr().String())
	servicePlugins(t, `{"port": `+port+`}`, nil)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3425")
	spec := listed(t, serviceMux(false)).Spec

	ask := func(web bool, scheme, host string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"spec": spec})
		r := httptest.NewRequest("POST", "/api/plugin-pages/framed", strings.NewReader(string(body)))
		r.Host = host
		if scheme != "" {
			r = r.WithContext(context.WithValue(r.Context(), windowSchemeKey{}, scheme))
		}
		w := do(serviceMux(web), r)
		var out map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("framed: %d %s %v", w.Code, w.Body, err)
		}
		return out["refused"]
	}
	for _, c := range []struct {
		policy, scheme, host string
		web                  bool
		want                 string
	}{
		{"default-src 'self'; connect-src 'self' http: https:; frame-ancestors *", "wails", "localhost", false, "frame-ancestors *"},
		{"default-src 'self'; frame-ancestors * wails:", "wails", "localhost", false, ""},
		{"frame-ancestors 'none'", "wails", "localhost", false, ""},
		{"default-src 'self'", "wails", "localhost", false, ""},
		{"", "wails", "localhost", false, ""},
		// Windows' window is http://wails.localhost, which * takes
		{"frame-ancestors *", "http", "wails.localhost", false, ""},
		// a browser's page: the server proxies its service
		{"frame-ancestors *", "", "127.0.0.1:3425", true, ""},
		{"frame-ancestors *", "", "127.0.0.1:3425", false, ""},
	} {
		mu.Lock()
		policy = c.policy
		mu.Unlock()
		if got := ask(c.web, c.scheme, c.host); got != c.want {
			t.Errorf("%q to %s://%s (web %v): refused %q, want %q", c.policy, c.scheme, c.host, c.web, got, c.want)
		}
	}

	// a service that doesn't answer is not known: nothing is said
	mu.Lock()
	policy = "frame-ancestors *"
	mu.Unlock()
	svc.Close()
	if got := ask(false, "wails", "localhost"); got != "" {
		t.Errorf("a service that's down: refused %q, want nothing", got)
	}
	// a page that isn't one, nothing
	body := `{"spec": "nope"}`
	r := httptest.NewRequest("POST", "/api/plugin-pages/framed", strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), windowSchemeKey{}, "wails"))
	if w := do(serviceMux(false), r); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "{}" {
		t.Errorf("no such page: %d %s", w.Code, w.Body)
	}
}
