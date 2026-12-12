package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// A tunnel or proxy on this computer (cloudflared, ngrok, Tailscale serve,
// frp, Caddy) reaches the gateway on loopback for clients anywhere (#1022).
// What it forwards carries a forwarding header, and is answered as from
// another machine: refused while magpie isn't shared, and with sharing on
// only with an enabled gateway key — on every route, the model calls, the
// quotas, the MCP sign-ins. An agent on loopback without those headers is
// let in as before, with any token.
func TestProxiedLoopbackNeedsTheKey(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	reached := ""
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = access.Caller(r.Context()).KeyID + "|" + r.Header.Get("Authorization")
	}))
	call := func(path string, hdr ...string) (int, string) {
		reached = ""
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = "127.0.0.1:51234"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	// what each puts on a request it passes on
	tunnels := map[string][]string{
		"cloudflared":     {"Cf-Connecting-IP", "203.0.113.9", "X-Forwarded-For", "203.0.113.9", "Cf-Ray", "8c1f-SJC"},
		"ngrok":           {"X-Forwarded-For", "198.51.100.4", "X-Forwarded-Proto", "https"},
		"nginx":           {"X-Real-IP", "198.51.100.4"},
		"RFC 7239":        {"Forwarded", "for=198.51.100.4;proto=https"},
		"Akamai":          {"True-Client-IP", "198.51.100.4"},
		"Tailscale serve": {"Tailscale-User-Login", "someone@example.com"},
	}

	if c, _ := call("/v1/messages", "Authorization", "Bearer magpie"); c != 200 || reached != "|Bearer magpie" {
		t.Fatal("an agent on loopback:", c, reached)
	}
	for name, hdr := range tunnels {
		c, body := call("/v1/messages", append([]string{"Authorization", "Bearer magpie"}, hdr...)...)
		if c != http.StatusForbidden || reached != "" || !strings.Contains(body, "proxy or tunnel") || !strings.Contains(body, "Share on local network") {
			t.Fatalf("%s, magpie not shared: %d %q reached=%q", name, c, body, reached)
		}
	}

	keys, secrets := newCaller(t, "Tunnel client") // shares magpie
	for name, hdr := range tunnels {
		for _, bad := range [][]string{nil, {"Authorization", "Bearer magpie"}, {"x-api-key", "sk-magpie-wrong"}} {
			if c, _ := call("/v1/messages", append(append([]string{}, bad...), hdr...)...); c != http.StatusUnauthorized || reached != "" {
				t.Fatalf("%s with %v: %d reached=%q", name, bad, c, reached)
			}
		}
		if c, _ := call("/v1/messages", append([]string{"Authorization", "Bearer " + secrets[0]}, hdr...)...); c != 200 || reached != keys[0].ID+"|Bearer magpie" {
			t.Fatalf("%s with the key: %d reached=%q", name, c, reached)
		}
	}
	if c, _ := call("/v1/messages", "Authorization", "Bearer anything"); c != 200 {
		t.Fatal("an agent on loopback, shared:", c)
	}
	access.Update("off-key", access.Change{Key: keys[0].ID})
	if c, _ := call("/v1/messages", "Authorization", "Bearer "+secrets[0], "Cf-Connecting-IP", "203.0.113.9"); c != http.StatusUnauthorized {
		t.Fatal("a disabled key through the tunnel:", c)
	}

	// a proxy that signs its own clients in is said to be trusted
	t.Setenv("MAGPIE_TRUST_PROXY", "1")
	s := settings.Load()
	s.LAN = false
	settings.Save(s)
	if c, _ := call("/v1/messages", "Authorization", "Bearer magpie", "X-Forwarded-For", "10.0.0.2"); c != 200 {
		t.Fatal("MAGPIE_TRUST_PROXY:", c)
	}
	t.Setenv("MAGPIE_TRUST_PROXY", "")

	// MAGPIE_ADDR on loopback is closed to a tunnel; one on the network
	// asks it for a gateway key, as it asks everyone else
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:4555")
	if c, _ := call("/v1/messages", "Cf-Connecting-IP", "203.0.113.9"); c != http.StatusForbidden {
		t.Fatal("MAGPIE_ADDR on loopback, through a tunnel:", c)
	}
	t.Setenv("MAGPIE_ADDR", "0.0.0.0:4555")
	if c, _ := call("/v1/messages", "Authorization", "Bearer magpie", "Cf-Connecting-IP", "203.0.113.9"); c != http.StatusUnauthorized {
		t.Fatal("MAGPIE_ADDR on the network, through a tunnel, no key:", c)
	}
}

// TestProxiedRefusalNamesTheHeader: a request on loopback with a
// forwarding header, magpie not shared, is refused whatever the header
// says, a loopback or Trae CN's address on its side included (#3439,
// #5073: Trae CN's custom models are called from Trae's servers and
// replayed here by its client, X-Forwarded-For fc00::1), with or without
// a key; the refusal names each forwarding header that came and its value,
// and no other header.
func TestProxiedRefusalNamesTheHeader(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	reached := false
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	long := strings.Repeat("203.0.113.9, ", 10)
	cases := []struct {
		name string
		hdr  []string
		want []string
	}{
		{"Trae CN", []string{"X-Forwarded-For", "fc00::1"}, []string{"X-Forwarded-For: fc00::1"}},
		{"loopback XFF", []string{"X-Forwarded-For", "127.0.0.1"}, []string{"X-Forwarded-For: 127.0.0.1"}},
		{"loopback v6 XFF and X-Real-IP", []string{"X-Forwarded-For", "::1", "X-Real-IP", "::1"}, []string{"X-Forwarded-For: ::1", "X-Real-IP: ::1"}},
		{"cloudflared", []string{"Cf-Connecting-IP", "203.0.113.9", "X-Forwarded-For", "203.0.113.9", "Cf-Ray", "8c1f-SJC", "Cf-Ipcountry", "US"}, []string{"X-Forwarded-For: 203.0.113.9", "Cf-Connecting-IP: 203.0.113.9", "Cf-Ray: 8c1f-SJC"}},
		{"RFC 7239", []string{"Forwarded", "for=198.51.100.4;proto=https"}, []string{"Forwarded: for=198.51.100.4;proto=https"}},
		{"Akamai", []string{"True-Client-IP", "198.51.100.4"}, []string{"True-Client-IP: 198.51.100.4"}},
		{"Tailscale serve", []string{"Tailscale-User-Login", "someone@example.com", "X-Forwarded-For", "fd7a:115c:a1e0::1"}, []string{"Tailscale-User-Login: someone@example.com", "X-Forwarded-For: fd7a:115c:a1e0::1"}},
		{"a long chain", []string{"X-Forwarded-For", long}, []string{"X-Forwarded-For: " + long[:64] + "…"}},
	}
	for _, c := range cases {
		for _, auth := range [][]string{nil, {"Authorization", "Bearer magpie"}, {"x-api-key", "sk-magpie-wrong"}} {
			reached = false
			r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
			r.RemoteAddr = "127.0.0.1:51234"
			hdr := append(append([]string{}, auth...), c.hdr...)
			for i := 0; i+1 < len(hdr); i += 2 {
				r.Header.Set(hdr[i], hdr[i+1])
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != http.StatusForbidden || reached {
				t.Fatalf("%s %v: %d reached=%v %q", c.name, auth, w.Code, reached, body)
			}
			for _, want := range c.want {
				if !strings.Contains(body, want) {
					t.Fatalf("%s: the refusal doesn't name %q: %q", c.name, want, body)
				}
			}
			if strings.Contains(body, "Cf-Ipcountry") || strings.Contains(body, "sk-magpie-wrong") || strings.Contains(body, long) {
				t.Fatalf("%s: the refusal names more than the forwarding headers: %q", c.name, body)
			}
		}
	}
}

// The gateway's own routes that answer this computer only — quotas, the
// MCP sign-ins, the Omarchy theme — don't take a tunnel's request for one.
func TestProxiedLoopbackRoutes(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	h := lanGuard(New().Handler())
	call := func(method, path string, hdr ...string) int {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "127.0.0.1:51234"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	cf := []string{"Cf-Connecting-IP", "203.0.113.9", "Host", "magpie.example.com"}
	if c := call("GET", "/v1/magpie/quotas"); c != 200 {
		t.Fatal("quotas on loopback:", c)
	}
	for _, p := range []string{"/v1/magpie/quotas", "/v1/magpie/quotas/history", "/v1/models", "/v1/magpie/omarchy"} {
		if c := call("GET", p, cf...); c != http.StatusForbidden {
			t.Fatal(p, "through a tunnel, not shared:", c)
		}
	}
	if c := call("POST", "/mcp/docs", cf...); c != http.StatusForbidden {
		t.Fatal("MCP through a tunnel, not shared:", c)
	}
	_, secrets := newCaller(t, "Tunnel client")
	if c := call("GET", "/v1/magpie/quotas", cf...); c != http.StatusUnauthorized {
		t.Fatal("quotas through a tunnel without the key:", c)
	}
	if c := call("GET", "/v1/magpie/quotas", append([]string{"x-api-key", secrets[0]}, cf...)...); c != 200 {
		t.Fatal("quotas through a tunnel with the key:", c)
	}
	if c := call("GET", "/v1/magpie/omarchy", append([]string{"x-api-key", secrets[0]}, cf...)...); c != http.StatusForbidden {
		t.Fatal("the Omarchy theme is this machine's only:", c)
	}
	if c := call("POST", "/mcp/docs", cf...); c != http.StatusUnauthorized {
		t.Fatal("MCP through a tunnel without the key:", c)
	}
}

// Sharing keeps a host MAGPIE_ADDR names (#1112): a gateway kept on
// loopback behind Tailscale Serve asks what Serve forwards for a gateway
// key once shared, and still listens on loopback alone; the addresses it
// offers other machines are the one it listens on, or none on loopback.
func TestSharedKeepsPinnedAddr(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:4555")
	reached := false
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	call := func(hdr ...string) int {
		reached = false
		r := httptest.NewRequest("GET", "/v1/models", nil)
		r.RemoteAddr = "127.0.0.1:51234"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	serve := []string{"Tailscale-User-Login", "someone@example.com", "X-Forwarded-For", "100.64.0.7"}

	_, secrets := newCaller(t, "Tailnet laptop") // shares magpie
	if a := listenAddr(); a != "127.0.0.1:4555" {
		t.Fatal("shared, MAGPIE_ADDR on loopback, listens on", a)
	}
	if u := LANURLs(); len(u) != 0 {
		t.Fatal("shared on loopback offers", u)
	}
	for _, bad := range [][]string{nil, {"Authorization", "Bearer magpie"}, {"x-api-key", "sk-magpie-wrong"}} {
		if c := call(append(append([]string{}, bad...), serve...)...); c != http.StatusUnauthorized || reached {
			t.Fatalf("through Serve with %v: %d reached=%v", bad, c, reached)
		}
	}
	if c := call(append([]string{"Authorization", "Bearer " + secrets[0]}, serve...)...); c != 200 || !reached {
		t.Fatal("through Serve with the key:", c)
	}
	if c := call("Authorization", "Bearer anything"); c != 200 {
		t.Fatal("an agent on loopback:", c)
	}

	t.Setenv("MAGPIE_ADDR", "100.64.0.1:4555")
	if a := listenAddr(); a != "100.64.0.1:4555" {
		t.Fatal("shared, MAGPIE_ADDR on one address, listens on", a)
	}
	if u := LANURLs(); len(u) != 1 || u[0] != "http://100.64.0.1:4555" {
		t.Fatal("shared on one address offers", u)
	}
	// every interface, said or left to Settings, is every interface still
	for _, a := range []string{"0.0.0.0:4555", "[::]:4555", ":4555"} {
		t.Setenv("MAGPIE_ADDR", a)
		if got := listenAddr(); got != "0.0.0.0:4555" {
			t.Fatal("shared, MAGPIE_ADDR", a, "listens on", got)
		}
	}
	t.Setenv("MAGPIE_ADDR", "")
	if got := listenAddr(); got != "0.0.0.0:"+Port() {
		t.Fatal("shared from Settings listens on", got)
	}
}

// TestEveryTunnelMarkIsProxied: a tunnel's own mark alone, with no
// caller's address beside it, makes a request on loopback another
// machine's: Cloudflare's Cf-Ray and Cdn-Loop, Tailscale Funnel's
// Tailscale-Funnel-Request, a proxy's X-Forwarded-Host and Via. Refused
// while nothing answers tunnels, named in the refusal, and with Answer
// tunnels on this computer asked for the gateway key.
func TestEveryTunnelMarkIsProxied(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	h := lanGuard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	call := func(hdr ...string) (int, string) {
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.RemoteAddr = "127.0.0.1:51234"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	marks := [][2]string{
		{"Cf-Ray", "8c1f2a3b4c5d6e7f-SJC"},
		{"Cdn-Loop", "cloudflare"},
		{"Tailscale-Funnel-Request", "?1"},
		{"X-Forwarded-Host", "magpie.example.com"},
		{"Via", "1.1 Caddy"},
	}
	for _, m := range marks {
		c, body := call("Authorization", "Bearer magpie", m[0], m[1])
		if c != http.StatusForbidden || !strings.Contains(body, "proxy or tunnel") || !strings.Contains(body, m[0]+": "+m[1]) {
			t.Fatalf("%s alone, nothing answers tunnels: %d %q", m[0], c, body)
		}
	}
	key, secret := tunnelKey(t, "Tunnel client")
	setTunnels(t, true)
	for _, m := range marks {
		if c, _ := call("Authorization", "Bearer magpie", m[0], m[1]); c != http.StatusUnauthorized {
			t.Fatalf("%s alone, tunnels on, no key: %d", m[0], c)
		}
		if c, _ := call("Authorization", "Bearer "+secret, m[0], m[1]); c != 200 {
			t.Fatalf("%s alone, tunnels on, key %s: %d", m[0], key, c)
		}
	}
	if c, _ := call("Authorization", "Bearer magpie"); c != 200 {
		t.Fatal("an agent on loopback:", c)
	}
}
