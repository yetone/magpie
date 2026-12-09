package gui

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// signInHostsRig: the trace page at trace.example.invalid:80 and every
// vendor host on one local TLS server, reached only through a proxy (a
// direct dial to them fails). The client is the check's, its
// certificates unchecked for the local server.
func signInHostsRig(t *testing.T) (trace, vendor string) {
	t.Helper()
	tr := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		fmt.Fprint(rw, "fl=1\nip=203.0.113.9\nloc=US\n")
	}))
	t.Cleanup(tr.Close)
	v := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, "/login", http.StatusFound) // any answer is reached
	}))
	t.Cleanup(v.Close)
	old := proxyTraceURL
	proxyTraceURL = "http://trace.example.invalid/cdn-cgi/trace"
	t.Cleanup(func() { proxyTraceURL = old })
	base := &http.Transport{Proxy: netproxy.Func, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, "127.0.0.1:") {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		return nil, fmt.Errorf("dial %s: this test reaches nothing direct", addr)
	}
	t.Cleanup(base.CloseIdleConnections)
	oldClient := proxyTestClient
	proxyTestClient = &http.Client{Transport: netproxy.Dispatch(base)}
	t.Cleanup(func() { proxyTestClient = oldClient })
	return tr.Listener.Addr().String(), v.Listener.Addr().String()
}

// YaCo on Discord: a sign-in's Test passed while Claude Code's token
// exchange through the same proxy ended "Proxy connection ended before
// receiving CONNECT response". The proxy carried the trace page and hung
// up on platform.claude.com. The sign-in's Test now asks the hosts the
// sign-in reaches through the proxy too, and a proxy that won't carry
// one fails, naming the host and the proxy as the user saved it. A proxy
// that carries them all passes, over HTTP CONNECT and SOCKS5 alike; a
// Test for no sign-in (or a plugin's) asks only the trace page, as
// before.
func TestSignInProxyTestAsksTheSignInsHosts(t *testing.T) {
	call, state := proxiesRig(t)
	trace, vendor := signInHostsRig(t)
	test := func(in map[string]string) proxyTestJSON {
		t.Helper()
		b, _ := json.Marshal(in)
		code, body := call("/api/proxies/test", string(b))
		var out proxyTestJSON
		if err := json.Unmarshal([]byte(body), &out); code != 200 || err != nil {
			t.Fatalf("%s: %d %s", b, code, body)
		}
		return out
	}
	all := map[string]string{"trace.example.invalid:80": trace, "platform.claude.com:443": vendor, "api.anthropic.com:443": vendor}
	notClaude := map[string]string{"trace.example.invalid:80": trace, "api.anthropic.com:443": vendor}
	for _, socks := range []bool{false, true} {
		kind := map[bool]string{false: "HTTP", true: "SOCKS5"}[socks]
		good, goodAsked := testenv.VendorProxy(t, socks, all)
		if out := test(map[string]string{"choice": good, "agent": "claude"}); !out.OK || out.Host != "" || out.IP != "203.0.113.9" {
			t.Errorf("%s proxy carrying every host: %+v", kind, out)
		}
		if got := strings.Join(goodAsked(), " "); !strings.Contains(got, "platform.claude.com:443") || !strings.Contains(got, "api.anthropic.com:443") {
			t.Errorf("%s proxy wasn't asked for the sign-in's hosts: %s", kind, got)
		}

		bad, badAsked := testenv.VendorProxy(t, socks, notClaude)
		out := test(map[string]string{"choice": bad, "agent": "claude"})
		if out.OK || out.Host != "platform.claude.com" || out.Error == "" || out.Direct {
			t.Errorf("%s proxy refusing platform.claude.com: %+v", kind, out)
		}
		if !strings.Contains(out.Why, "{host}") || out.Addr == "" || strings.Contains(out.Error, "\n") {
			t.Errorf("%s: no reason with the proxy and the host: %+v", kind, out)
		}
		if n := len(badAsked()); n < 2 {
			t.Errorf("%s: asked %v", kind, badAsked())
		}
		// no sign-in named, or one magpie knows no hosts of: the trace page alone
		for _, agent := range []string{"", "some-plugin"} {
			if out := test(map[string]string{"choice": bad, "agent": agent}); !out.OK {
				t.Errorf("%s, agent %q: %+v", kind, agent, out)
			}
		}
	}

	// a saved proxy is named as the user saved it
	bad, _ := testenv.VendorProxy(t, false, notClaude)
	if code, body := call("/api/proxies/save", `{"name":"美国","url":"`+bad+`"}`); code != 200 {
		t.Fatalf("save %d %s", code, body)
	}
	id := state().SavedProxies[0].ID
	out := test(map[string]string{"choice": settings.ProxyRef(id), "agent": "claude"})
	if out.OK || out.Host != "platform.claude.com" || out.Addr != "美国" {
		t.Fatalf("a saved proxy refusing platform.claude.com: %+v", out)
	}
	// the global proxy, set to it, the same
	cur := settings.Load()
	cur.Proxy = settings.ProxyRef(id)
	if err := settings.Save(cur); err != nil {
		t.Fatal(err)
	}
	if out := test(map[string]string{"choice": "", "agent": "claude"}); out.OK || out.Host != "platform.claude.com" || out.Addr != "美国" {
		t.Fatalf("the global proxy refusing platform.claude.com: %+v", out)
	}
}
