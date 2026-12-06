package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// forwardedFor reads the client a proxy says it passed on from each header
// a proxy writes, the left-most of a list, and nothing that names no
// address, the proxy itself, or loopback beside a loopback proxy.
func TestForwardedForReads(t *testing.T) {
	peer := netip.MustParseAddr("10.42.0.7")
	for _, c := range []struct {
		hdr  []string
		want string
	}{
		{nil, ""},
		{[]string{"X-Forwarded-For", "203.0.113.5"}, "203.0.113.5"},
		{[]string{"X-Forwarded-For", "203.0.113.5, 10.42.0.3, 10.42.0.7"}, "203.0.113.5"},
		{[]string{"X-Forwarded-For", " 203.0.113.5:4711 ,10.0.0.1"}, "203.0.113.5"},
		{[]string{"X-Forwarded-For", "[2001:db8::17]:4711"}, "2001:db8::17"},
		{[]string{"X-Forwarded-For", "::ffff:203.0.113.5"}, "203.0.113.5"},
		{[]string{"X-Forwarded-For", "fe80::1%eth0"}, "fe80::1"},
		{[]string{"X-Forwarded-For", "unknown, 203.0.113.5"}, ""},
		{[]string{"X-Forwarded-For", "desk.example.com"}, ""},
		{[]string{"X-Forwarded-For", strings.Repeat("1", 200)}, ""},
		{[]string{"X-Real-IP", "198.51.100.2"}, "198.51.100.2"},
		{[]string{"Cf-Connecting-IP", "198.51.100.3"}, "198.51.100.3"},
		{[]string{"True-Client-IP", "198.51.100.4"}, "198.51.100.4"},
		{[]string{"Forwarded", `for=192.0.2.60;proto=http;by=203.0.113.43`}, "192.0.2.60"},
		{[]string{"Forwarded", `For="[2001:db8:cafe::17]:4711", for=10.42.0.3`}, "2001:db8:cafe::17"},
		{[]string{"Forwarded", `for=_hidden`}, ""},
		{[]string{"Forwarded", `proto=https`}, ""},
		// a proxy writes its single-value header whole; a list a client
		// can begin itself comes after it
		{[]string{"X-Forwarded-For", "6.6.6.6", "X-Real-IP", "198.51.100.2"}, "198.51.100.2"},
		// one that names nothing gives way to the next
		{[]string{"X-Real-IP", "garbage", "X-Forwarded-For", "203.0.113.5"}, "203.0.113.5"},
		// the proxy naming itself says nothing more than its address
		{[]string{"X-Forwarded-For", "10.42.0.7"}, ""},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		for i := 0; i+1 < len(c.hdr); i += 2 {
			r.Header.Set(c.hdr[i], c.hdr[i+1])
		}
		if got := forwardedFor(r, peer); got != c.want {
			t.Errorf("%q: %q, want %q", c.hdr, got, c.want)
		}
	}

	// magpie web's page port passes a loopback page on as X-Forwarded-For
	lo := netip.MustParseAddr("127.0.0.1")
	for _, f := range []string{"127.0.0.1", "::1", "127.0.0.1:5000"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Forwarded-For", f)
		if got := forwardedFor(r, lo); got != "" {
			t.Errorf("loopback %q beside a loopback proxy: %q", f, got)
		}
	}
	// a tunnel on this computer passing on another computer's request
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := forwardedFor(r, lo); got != "203.0.113.9" {
		t.Errorf("a tunnel's client: %q", got)
	}

	r = httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.42.0.7:51234"
	r.Header.Set("X-Forwarded-For", "203.0.113.5")
	if got := PeerText(r); got != "10.42.0.7:51234, forwarded for 203.0.113.5" {
		t.Errorf("PeerText: %q", got)
	}
	r.Header.Del("X-Forwarded-For")
	if got := PeerText(r); got != "10.42.0.7:51234" {
		t.Errorf("PeerText with no header: %q", got)
	}
}

// fwdServer serves a gateway shared with the LAN under a key, whose
// clients' names are looked up by look; it gives the guarded handler and
// the key.
func fwdServer(t *testing.T, look func(netip.Addr) string) (*Server, http.Handler, string) {
	t.Helper()
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.LAN, s.LANKey = true, "sk-magpie-test-lan-fwd"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := access.MigrateLegacyLANKey(); err != nil {
		t.Fatal(err)
	}
	was := clientNames
	clientNames = &nameCache{ttl: time.Hour, missTTL: time.Hour, max: 8, look: func(_ context.Context, a netip.Addr) string { return look(a) }}
	t.Cleanup(func() { clientNames = was })
	srv := New()
	return srv, lanGuard(srv.Handler()), s.LANKey
}

func fwdDo(h http.Handler, method, path, from string, body io.Reader, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, body)
	r.RemoteAddr = from
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// justforlxz on X: magpie in a cluster behind an ingress drew every client
// as the ingress's pod, by the odd name the cluster's DNS gives it. The
// route the Routing page reads names the client the ingress says it passed
// on, beside the ingress, and that address is never looked up.
func TestRouteNamesTheForwardedClient(t *testing.T) {
	srv, h, key := fwdServer(t, func(netip.Addr) string { return "" })
	w := fwdDo(h, "POST", "/v1/chat/completions", "10.42.0.7:40000", strings.NewReader(chatReq),
		"Authorization", "Bearer "+key, "X-Forwarded-For", "192.168.50.5, 10.42.0.7")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if rt := lastRoute(srv); rt.Client != "10.42.0.7" || rt.ClientFwd != "192.168.50.5" {
		t.Fatalf("route: client %q fwd %q", rt.Client, rt.ClientFwd)
	}

	// as the trace tells it, which the Routing page plays
	w = fwdDo(srv.Handler(), "GET", "/v1/magpie/trace", "127.0.0.1:50123", nil)
	var tr struct {
		Routes []struct {
			Client    string `json:"client"`
			ClientFwd string `json:"clientFwd"`
		} `json:"routes"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &tr) != nil || len(tr.Routes) == 0 {
		t.Fatal("trace:", w.Code, w.Body)
	}
	if got := tr.Routes[len(tr.Routes)-1]; got.Client != "10.42.0.7" || got.ClientFwd != "192.168.50.5" {
		t.Fatalf("the trace's route: %+v", got)
	}

	// an ingress on this computer (a tunnel to loopback) has its address
	// said, so the client it passed on isn't drawn as this computer's
	w = fwdDo(h, "POST", "/v1/chat/completions", "127.0.0.1:40001", strings.NewReader(chatReq),
		"Authorization", "Bearer "+key, "X-Forwarded-For", "10.8.0.4")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if rt := lastRoute(srv); rt.Client != "127.0.0.1" || rt.ClientFwd != "10.8.0.4" || rt.ClientName != "" {
		t.Fatalf("through a tunnel here: %+v", rt)
	}
	// and a request made here with no proxy is this computer's, as before
	if w = fwdDo(h, "POST", "/v1/chat/completions", "127.0.0.1:40002", strings.NewReader(chatReq)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if rt := lastRoute(srv); rt.Client != "" || rt.ClientFwd != "" {
		t.Fatalf("this computer: %+v", rt)
	}

	// a LAN address a header names would be looked up the moment it was
	// asked for: only the ingress's own is in the cache
	clientNames.mu.Lock()
	defer clientNames.mu.Unlock()
	for a := range clientNames.m {
		if a.String() != "10.42.0.7" {
			t.Fatalf("asked the network about %s, an address a header named", a)
		}
	}
	if clientNames.m[netip.MustParseAddr("10.42.0.7")] == nil {
		t.Fatal("the ingress's own address was never looked up")
	}
}

// Forwarding headers are anyone's to write, so they only name: a request
// that claims to come from loopback, this computer or an allowed address
// is judged by its connection's address as before.
func TestForwardedClientGainsNothing(t *testing.T) {
	_, h, key := fwdServer(t, func(netip.Addr) string { return "" })
	for _, claim := range []string{"127.0.0.1", "::1", "192.168.1.9"} {
		for _, hdr := range fwdHeaders {
			v := claim
			if hdr == "Forwarded" {
				v = `for="` + claim + `"`
			}
			// no key from another computer: refused, whatever it claims
			if w := fwdDo(h, "POST", "/v1/chat/completions", "10.42.0.7:40000", strings.NewReader(chatReq), hdr, v); w.Code != http.StatusUnauthorized {
				t.Fatalf("%s: %s without a key: %d %s", hdr, v, w.Code, w.Body)
			}
			// the trace stays this computer's
			if w := fwdDo(h, "GET", "/v1/magpie/trace", "10.42.0.7:40000", nil, "Authorization", "Bearer "+key, hdr, v); w.Code != http.StatusForbidden {
				t.Fatalf("%s: %s reached the trace: %d %s", hdr, v, w.Code, w.Body)
			}
		}
	}

	// the allow list judges the connection, not the client it names
	t.Setenv(AllowIPsEnv, "192.168.1.0/24")
	for _, hdr := range fwdHeaders {
		v := "192.168.1.9"
		if hdr == "Forwarded" {
			v = "for=" + v
		}
		if w := fwdDo(h, "POST", "/v1/chat/completions", "10.42.0.7:40000", strings.NewReader(chatReq), "Authorization", "Bearer "+key, hdr, v); w.Code != http.StatusForbidden {
			t.Fatalf("%s naming an allowed address let 10.42.0.7 in: %d %s", hdr, w.Code, w.Body)
		}
	}
	if w := fwdDo(h, "POST", "/v1/chat/completions", "192.168.1.9:40000", strings.NewReader(chatReq), "Authorization", "Bearer "+key, "X-Forwarded-For", "10.42.0.7"); w.Code != 200 {
		t.Fatalf("an allowed computer naming another was refused: %d %s", w.Code, w.Body)
	}
}
