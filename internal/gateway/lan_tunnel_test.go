package gateway

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
)

// tunnelKey adds an enabled gateway key without sharing magpie on the
// network (newCaller turns LAN on), and returns its id and secret.
func tunnelKey(t *testing.T, name string) (string, string) {
	t.Helper()
	secret, err := access.Update("add-key", access.Change{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	return keys[len(keys)-1].ID, secret
}

func setTunnels(t *testing.T, on bool) {
	t.Helper()
	if err := settings.SetTunnels(on); err != nil {
		t.Fatal(err)
	}
	if st := settings.Shared(); st.Tunnels != on || st.LAN {
		t.Fatalf("settings: tunnels %v, LAN %v", st.Tunnels, st.LAN)
	}
}

// ZhenZhi on Discord: a cloud agent (Capy) reaches magpie through a
// Cloudflare Tunnel, a quick tunnel or Tailscale Funnel to the gateway's
// port on loopback, and wasn't answered unless magpie was shared on the
// local network, which listens on every interface. Settings → Network and
// sharing → Advanced → Answer tunnels on this computer answers such a
// request with an enabled gateway key, exactly as a shared LAN's is, with
// sharing off and the gateway still on loopback alone. Off, it is refused
// as before; a peer on the LAN, and magpie web's page port, still need
// sharing; an agent on loopback without forwarding headers is let in on
// any token, as ever.
func TestTunnelsAnsweredWithTheKey(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	reached, shared := "", false
	h := lanGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = access.Caller(r.Context()).KeyID + "|" + r.Header.Get("Authorization")
		shared = sharedWith(r)
	}))
	call := func(peer string, hdr ...string) (int, string) {
		reached, shared = "", false
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		r.RemoteAddr = peer
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const here, v6, lanPeer = "127.0.0.1:51234", "[::1]:51234", "192.168.1.20:51234"
	tunnels := map[string][]string{
		"cloudflared named tunnel": {"Cf-Connecting-IP", "203.0.113.9", "X-Forwarded-For", "203.0.113.9", "Cf-Ray", "8c1f-SJC"},
		"cloudflared quick tunnel": {"X-Forwarded-For", "203.0.113.9", "Cf-Connecting-IP", "203.0.113.9"},
		"Tailscale Funnel":         {"X-Forwarded-For", "203.0.113.9", "X-Forwarded-Proto", "https"},
		"ngrok":                    {"X-Forwarded-For", "198.51.100.4", "X-Forwarded-Proto", "https"},
		"RFC 7239":                 {"Forwarded", "for=198.51.100.4;proto=https"},
	}
	id, secret := tunnelKey(t, "Capy")

	// off (the default): refused as before, with or without the key
	for name, hdr := range tunnels {
		for _, auth := range [][]string{nil, {"Authorization", "Bearer " + secret}} {
			c, body := call(here, append(append([]string{}, auth...), hdr...)...)
			if c != http.StatusForbidden || reached != "" || !strings.Contains(body, "proxy or tunnel") || !strings.Contains(body, "Answer tunnels on this computer") {
				t.Fatalf("off, %s %v: %d %q reached=%q", name, auth, c, body, reached)
			}
		}
	}

	setTunnels(t, true)
	for _, peer := range []string{here, v6} {
		for name, hdr := range tunnels {
			for _, bad := range [][]string{nil, {"Authorization", "Bearer magpie"}, {"x-api-key", "sk-magpie-wrong"}, {"Authorization", "Bearer sk-magpie-" + strings.Repeat("0", 32)}} {
				if c, body := call(peer, append(append([]string{}, bad...), hdr...)...); c != http.StatusUnauthorized || reached != "" {
					t.Fatalf("on, %s %s with %v: %d %q reached=%q", peer, name, bad, c, body, reached)
				}
			}
			if c, body := call(peer, append([]string{"Authorization", "Bearer " + secret}, hdr...)...); c != 200 || reached != id+"|Bearer magpie" || !shared {
				t.Fatalf("on, %s %s with the key: %d %q reached=%q shared=%v", peer, name, c, body, reached, shared)
			}
			if c, _ := call(peer, append([]string{"x-api-key", secret}, hdr...)...); c != 200 || !strings.HasPrefix(reached, id+"|") {
				t.Fatalf("on, %s %s with the key as x-api-key: %d reached=%q", peer, name, c, reached)
			}
		}
	}
	// the gateway still listens on loopback alone
	if a := listenAddr(); !strings.HasPrefix(a, "127.0.0.1:") {
		t.Fatal("tunnels on, listens on", a)
	}
	// an agent on loopback is let in on any token, and isn't keyed
	if c, _ := call(here, "Authorization", "Bearer anything"); c != 200 || reached != "|Bearer anything" || shared {
		t.Fatalf("an agent on loopback: %d reached=%q shared=%v", c, reached, shared)
	}
	// a peer on the LAN still needs sharing, key or not
	for _, auth := range [][]string{nil, {"Authorization", "Bearer " + secret}} {
		if c, body := call(lanPeer, auth...); c != http.StatusForbidden || reached != "" || !strings.Contains(body, "isn't shared") {
			t.Fatalf("a LAN peer, tunnels on, %v: %d %q", auth, c, body)
		}
		if c, _ := call(lanPeer, append(append([]string{}, auth...), tunnels["ngrok"]...)...); c != http.StatusForbidden || reached != "" {
			t.Fatalf("a LAN peer with forwarding headers, tunnels on, %v: %d", auth, c)
		}
	}
	// magpie web's page port passes on whoever reached it, with
	// X-Forwarded-For: it still needs sharing
	if c, body := call(here, "Authorization", "Bearer "+secret, "X-Forwarded-For", "192.168.1.20", PagePortHeader, "1"); c != http.StatusForbidden || reached != "" || !strings.Contains(body, "page port") {
		t.Fatalf("the page port, tunnels on: %d %q", c, body)
	}
	// a key turned off is refused through the tunnel
	access.Update("off-key", access.Change{Key: id})
	if c, _ := call(here, append([]string{"Authorization", "Bearer " + secret}, tunnels["cloudflared quick tunnel"]...)...); c != http.StatusUnauthorized || reached != "" {
		t.Fatal("a disabled key through the tunnel:", c, reached)
	}
	access.Update("on-key", access.Change{Key: id})

	// with LAN sharing on too, a LAN peer is answered as before
	s := settings.Load()
	s.LAN = true
	settings.Save(s)
	if c, _ := call(lanPeer, "Authorization", "Bearer "+secret); c != 200 || !strings.HasPrefix(reached, id+"|") {
		t.Fatal("a LAN peer, shared:", c, reached)
	}
	if c, _ := call(lanPeer); c != http.StatusUnauthorized {
		t.Fatal("a LAN peer, shared, no key:", c)
	}
	// and off again, tunnels are refused again
	s = settings.Load()
	s.LAN = false
	settings.Save(s)
	setTunnels(t, false)
	if c, _ := call(here, append([]string{"Authorization", "Bearer " + secret}, tunnels["cloudflared named tunnel"]...)...); c != http.StatusForbidden || reached != "" {
		t.Fatal("turned off again:", c)
	}
}

// Every guard past lanGuard asks the same keyedFrom: the gateway's own
// routes answer a tunnel's request with the key once tunnels are taken
// in, and keep those that are this computer's alone; callerGuard (the
// handler as embedded) names the key; an artifact's page reads as it
// does on the LAN.
func TestTunnelsReachTheRoutes(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	h := lanGuard(New().Handler())
	call := func(h http.Handler, method, path string, hdr ...string) (int, string) {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "127.0.0.1:51234"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	cf := []string{"Cf-Connecting-IP", "203.0.113.9", "X-Forwarded-For", "203.0.113.9", "Host", "magpie.example.com"}
	id, secret := tunnelKey(t, "Capy")
	for _, p := range []string{"/v1/magpie/quotas", "/v1/models"} {
		if c, _ := call(h, "GET", p, append([]string{"x-api-key", secret}, cf...)...); c != http.StatusForbidden {
			t.Fatal(p, "through a tunnel, tunnels off:", c)
		}
	}
	setTunnels(t, true)
	for _, p := range []string{"/v1/magpie/quotas", "/v1/models"} {
		if c, _ := call(h, "GET", p, cf...); c != http.StatusUnauthorized {
			t.Fatal(p, "through a tunnel without the key:", c)
		}
		if c, body := call(h, "GET", p, append([]string{"x-api-key", secret}, cf...)...); c != 200 {
			t.Fatal(p, "through a tunnel with the key:", c, body)
		}
	}
	if c, _ := call(h, "GET", "/v1/magpie/omarchy", append([]string{"x-api-key", secret}, cf...)...); c != http.StatusForbidden {
		t.Fatal("the Omarchy theme is this machine's only:", c)
	}
	if c, _ := call(h, "POST", "/mcp/docs", cf...); c != http.StatusUnauthorized {
		t.Fatal("MCP through a tunnel without the key:", c)
	}

	// an artifact's page: as on the LAN, its id opens it read-only, not
	// refused as this computer's alone
	if _, body := call(h, "GET", ArtifactPagePath+"0123456789abcdef0123456789abcdef/", cf...); strings.Contains(body, "opens in a browser on this computer") {
		t.Fatal("an artifact's page through a tunnel, tunnels on:", body)
	}

	// callerGuard, with no lanGuard before it, names the key
	got := ""
	g := callerGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = access.Caller(r.Context()).KeyID }))
	if c, _ := call(g, "POST", "/v1/messages", append([]string{"Authorization", "Bearer " + secret}, cf...)...); c != 200 || got != id {
		t.Fatalf("callerGuard through a tunnel: %d %q", c, got)
	}
	setTunnels(t, false)
	got = ""
	if c, _ := call(g, "POST", "/v1/messages", append([]string{"Authorization", "Bearer " + secret}, cf...)...); c != 200 || got != "" {
		t.Fatalf("callerGuard through a tunnel, tunnels off: %d %q", c, got)
	}
}

// A guard that asks of a request whether one from elsewhere is answered
// asks keyedFrom, never the bare remoteKeyed, which doesn't know the
// tunnel the request came through: a guard asking it would refuse what
// lanGuard let in, or let in what it refused. Those allowed the bare one
// have no request to ask about.
func TestRemoteKeyedOnlyThroughKeyedFrom(t *testing.T) {
	allowed := map[string]string{
		"keyedFrom":         "the decision itself",
		"ArtifactsOpenAway": "magpie web's page port, which a tunnel isn't taken in through",
		"artifactPublish":   "the tool's text naming magpie web's address",
		"awakeState":        "whether anyone may call at any time (with tunnelsOn)",
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	seen := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "remoteKeyed" {
					name := fn.Name.Name
					if _, ok := allowed[name]; !ok {
						t.Errorf("%s: %s asks remoteKeyed(); a request's guard asks keyedFrom(r)", fset.Position(c.Pos()), name)
					}
					seen[name] = true
				}
				return true
			})
		}
	}
	for name := range allowed {
		if !seen[name] {
			t.Errorf("%s no longer asks remoteKeyed(): take it off the list", name)
		}
	}
}
