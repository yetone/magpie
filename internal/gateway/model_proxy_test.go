package gateway

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A model's own proxy (rigentei on X): one model of a provider goes
// through the proxy the user picked for it, while the provider's other
// models keep the provider's way. On A, which goes direct, m1 goes
// through a saved proxy; on B, which has its own proxy, m2 goes direct;
// on C, set to Direct, m1 follows the proxy in Settings. Chat turns and
// count_tokens alike, and the model list, which names no model, goes the
// provider's way.
func TestModelProxy(t *testing.T) {
	fresh(t)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	saved, own, global, direct := &seen{name: "saved proxy"}, &seen{name: "own proxy"}, &seen{name: "global proxy"}, &seen{name: "vendor"}
	savedProxy, ownProxy, globalProxy, vendor := httptest.NewServer(saved), httptest.NewServer(own), httptest.NewServer(global), httptest.NewServer(direct)
	for _, x := range []*httptest.Server{savedProxy, ownProxy, globalProxy, vendor} {
		t.Cleanup(x.Close)
	}
	var d net.Dialer
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if host, _, _ := net.SplitHostPort(addr); strings.HasSuffix(host, ".test") {
			addr = vendor.Listener.Addr().String()
		}
		return d.DialContext(ctx, network, addr)
	}
	transport := func() *http.Transport {
		return &http.Transport{Proxy: netproxy.Func, DialContext: dial, ResponseHeaderTimeout: 10 * time.Second}
	}
	defaultTransport := http.DefaultClient.Transport
	http.DefaultClient.Transport = netproxy.Dispatch(transport())
	t.Cleanup(func() { http.DefaultClient.Transport = defaultTransport })

	st := settings.Load()
	st.Proxy = globalProxy.URL
	st.Proxies = []settings.NamedProxy{{ID: "px", Name: "Japan", URL: savedProxy.URL}}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	for _, p := range []provider.Provider{
		{ID: "a", Name: "A", Key: "ka", Models: []string{"m1", "m2"}, Chat: "http://a.test/v1", Anthropic: "http://a.test", Proxy: "direct"},
		{ID: "b", Name: "B", Key: "kb", Models: []string{"m1", "m2"}, Chat: "http://b.test/v1", Proxy: ownProxy.URL},
		{ID: "c", Name: "C", Key: "kc", Models: []string{"m1", "m2"}, Chat: "http://c.test/v1", Proxy: "direct"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for ref, v := range map[string]string{"a/m1": "@px", "b/m2": "none", "c/m1": "global"} {
		if err := provider.SetModelProxy(ref, v); err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
	}
	if err := provider.SetModelProxy("a/m2", "@gone"); err == nil {
		t.Fatal("a saved proxy that isn't there was taken")
	}
	if err := provider.SetModelProxy("a/m2", "ftp://x"); err == nil {
		t.Fatal("an ftp:// proxy was taken")
	}
	if got := settings.Load().ModelProxies; len(got) != 3 || got["b/m2"] != "direct" || got["c/m1"] != "global" || got["a/m1"] != "@px" {
		t.Fatalf("kept: %v", got)
	}

	s := New()
	s.client = &http.Client{Transport: netproxy.Dispatch(transport())}
	all := []*seen{saved, own, global, direct}
	check := func(what string, by *seen, want string) {
		t.Helper()
		for _, x := range all {
			l := x.list()
			if x == by {
				if len(l) != 1 || l[0] != want {
					t.Fatalf("%s: %s was sent %v, want [%s]", what, x.name, l, want)
				}
			} else if len(l) != 0 {
				t.Fatalf("%s: %s was sent %v", what, x.name, l)
			}
		}
		for _, x := range all {
			x.reset()
		}
	}
	for _, c := range []struct {
		model string
		by    *seen
		want  string
	}{
		{"a/m1", saved, "a.test/v1/chat/completions"},
		{"a/m2", direct, "a.test/v1/chat/completions"},
		{"b/m1", own, "b.test/v1/chat/completions"},
		{"b/m2", direct, "b.test/v1/chat/completions"},
		{"c/m1", global, "c.test/v1/chat/completions"},
		{"c/m2", direct, "c.test/v1/chat/completions"},
	} {
		code, body := postAs(t, s, "", `{"model":"`+c.model+`","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "from "+c.by.name) {
			t.Fatalf("%s: %d %s", c.model, code, body)
		}
		check(c.model, c.by, c.want)
	}

	// count_tokens asks for the model too
	for _, c := range []struct {
		model string
		by    *seen
	}{{"a/m1", saved}, {"a/m2", direct}} {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(
			`{"model":"`+c.model+`","messages":[{"role":"user","content":"hi"}]}`)))
		check(c.model+"'s count", c.by, "a.test/v1/messages/count_tokens")
	}

	// a model list names no model: the provider's way
	pa, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pa.Fetch(context.Background()); err != nil {
		t.Fatalf("a's models: %v", err)
	}
	check("a's models", direct, "a.test/v1/models")

	// given back to the provider, m1 goes its way again
	if err := provider.SetModelProxy("a/m1", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := settings.Load().ModelProxies["a/m1"]; ok {
		t.Fatal("a/m1's proxy is still kept")
	}
	if code, body := postAs(t, s, "", `{"model":"a/m1","messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("a/m1 given back: %d %s", code, body)
	}
	check("a/m1 given back", direct, "a.test/v1/chat/completions")
}

// The saved proxy a model goes through is in use: it is listed with the
// model, and taking it away fails the model closed instead of sending it
// direct.
func TestModelProxyInUse(t *testing.T) {
	fresh(t)
	st := settings.Load()
	st.Proxies = []settings.NamedProxy{{ID: "px", Name: "Japan", URL: "http://127.0.0.1:9"}}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "ka", Models: []string{"m1"}, Chat: "http://a.test/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelProxy("a/m1", "@px"); err != nil {
		t.Fatal(err)
	}
	uses := provider.ProxyUses("px")
	if len(uses) != 1 || uses[0].Provider != "A" || uses[0].Model != "m1" {
		t.Fatalf("uses: %+v", uses)
	}
	pa, _ := provider.Find("a")
	if got := netproxy.Choice(pa.Via(provider.WithModel(context.Background(), "a", "m1"))); got != "@px" {
		t.Fatalf("m1's choice: %q", got)
	}
	if got := netproxy.Choice(pa.Via(provider.WithModel(context.Background(), "a", "m2"))); got != "" {
		t.Fatalf("m2's choice: %q", got)
	}
	if got := netproxy.Choice(pa.Via(provider.WithModel(context.Background(), "other", "m1"))); got != "" {
		t.Fatalf("another provider's m1 took a's: %q", got)
	}
}
