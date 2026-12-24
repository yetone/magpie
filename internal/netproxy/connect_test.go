package netproxy

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// silentHost is a TLS server that keeps what reaches it once TLS is made:
// nothing, from Connect. Its certificate is for example.com, 127.0.0.1
// and ::1.
type silentHost struct {
	ln    net.Listener
	addr  string
	mu    sync.Mutex
	made  int
	after []byte
	wg    sync.WaitGroup
}

func newSilentHost(t *testing.T, network, addr string) *silentHost {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	s.StartTLS()
	cfg := s.TLS.Clone()
	cfg.NextProtos = nil
	roots := s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	s.Close()
	ln, err := net.Listen(network, addr)
	if err != nil {
		t.Skipf("no %s here: %v", addr, err)
	}
	h := &silentHost{ln: ln, addr: ln.Addr().String()}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			h.wg.Add(1)
			go func() {
				defer h.wg.Done()
				defer c.Close()
				tc := tls.Server(c, cfg)
				if tc.Handshake() != nil {
					return
				}
				h.mu.Lock()
				h.made++
				h.mu.Unlock()
				b, _ := io.ReadAll(tc)
				h.mu.Lock()
				h.after = append(h.after, b...)
				h.mu.Unlock()
			}()
		}
	}()
	t.Cleanup(func() { ln.Close(); h.wg.Wait() })
	old := connectTLS
	connectTLS = roots
	t.Cleanup(func() { connectTLS = old })
	return h
}

// said is how many connections had TLS made on them and what came after,
// once every one of them is over.
func (h *silentHost) said(t *testing.T) (int, string) {
	t.Helper()
	h.ln.Close()
	h.wg.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.made, string(h.after)
}

// connectProxy is an HTTP proxy that takes every CONNECT to addr, and
// keeps what it was asked.
func connectVia(t *testing.T, addr string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.Host)
		mu.Unlock()
		if r.Method != http.MethodConnect {
			return
		}
		to, err := net.Dial("tcp", addr)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			to.Close()
			return
		}
		io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { io.Copy(to, rw); to.(*net.TCPConn).CloseWrite() }()
		io.Copy(c, to)
		c.Close()
		to.Close()
	}))
	t.Cleanup(s.Close)
	return s, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), asked...) }
}

func connectOnly(t *testing.T, ctx context.Context, raw string) (*url.URL, *url.URL, error) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	via, err := Connect(ctx, u)
	return u, via, err
}

// Connect makes the connection and the TLS a request would, and sends the
// host nothing on it: magpie doctor asks no vendor anything.
func TestConnectSendsNothing(t *testing.T) {
	clearProxyEnv(t)
	h := newSilentHost(t, "tcp4", "127.0.0.1:0")
	_, via, err := connectOnly(t, context.Background(), "https://"+h.addr+"/v1")
	if err != nil || via != nil {
		t.Fatalf("a host that answers: via %v, %v", via, err)
	}
	if n, b := h.said(t); n != 1 || b != "" {
		t.Fatalf("TLS made %d times, then %q sent: want once, and nothing", n, b)
	}
}

// Over IPv6 too, and the host isn't dialed over IPv4 for the next half
// hour because Connect hung up on it.
func TestConnectLeavesNoIPv4Mark(t *testing.T) {
	clearProxyEnv(t)
	h := newSilentHost(t, "tcp6", "[::1]:0")
	t.Cleanup(func() { v4Only.Lock(); v4Only.at = nil; v4Only.Unlock() })
	_, port, _ := net.SplitHostPort(h.addr)
	ctx := WithResolve(context.Background(), map[string][]string{"example.com": {"::1"}})
	if _, _, err := connectOnly(t, ctx, "https://example.com:"+port); err != nil {
		t.Fatal(err)
	}
	if n, b := h.said(t); n != 1 || b != "" {
		t.Fatalf("TLS made %d times, then %q sent: want once, and nothing", n, b)
	}

	// A connection cut before a byte came back is what marks a host, so a
	// plain http:// one, which has said nothing by then, and by a name the
	// dialer looks up: an IPv6 address itself is never marked (markV4).
	if ips, _ := net.LookupHost("localhost"); !slices.Contains(ips, "::1") {
		t.Skip("localhost has no IPv6 address here")
	}
	ln, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- err.Error()
			return
		}
		defer c.Close()
		b, _ := io.ReadAll(c)
		got <- string(b)
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	if _, _, err := connectOnly(t, context.Background(), "http://localhost:"+port); err != nil {
		t.Fatal(err)
	}
	if b := <-got; b != "" {
		t.Fatalf("%q sent: want nothing", b)
	}
	v4Only.Lock()
	defer v4Only.Unlock()
	if len(v4Only.at) != 0 {
		t.Fatalf("marked for IPv4: %v", v4Only.at)
	}
}

// Through the proxy a request would take, its CONNECT and the host's TLS
// included; one that refuses the login, or isn't there, is said so
// without the login.
func TestConnectThroughProxy(t *testing.T) {
	clearProxyEnv(t)
	h := newSilentHost(t, "tcp4", "127.0.0.1:0")
	p, asked := connectVia(t, h.addr)
	u, via, err := connectOnly(t, With(context.Background(), p.URL), "https://example.com/v1")
	if err != nil || via == nil || via.String() != p.URL || ProxyOnly(u, via) {
		t.Fatalf("https behind a proxy: via %v, proxy only %v, %v", via, via != nil && ProxyOnly(u, via), err)
	}
	if n, b := h.said(t); n != 1 || b != "" {
		t.Fatalf("TLS made %d times, then %q sent: want once, and nothing", n, b)
	}
	if a := asked(); len(a) != 1 || a[0] != "CONNECT example.com:443" {
		t.Fatalf("the proxy was asked %q", a)
	}

	// the host behind it is gone now
	_, via, err = connectOnly(t, With(context.Background(), p.URL), "https://example.com/v1")
	if err == nil {
		t.Fatal("a host its proxy can't reach was reached")
	}
	if s := ConnectError(via, err); s != "through "+strings.TrimPrefix(p.URL, "http://")+": Bad Gateway" {
		t.Fatalf("a proxy that can't reach the host: %q", s)
	}

	// a plain http:// address: only the proxy is known to be there, and
	// it is asked nothing
	before := len(asked())
	u, via, err = connectOnly(t, With(context.Background(), p.URL), "http://example.com/v1")
	if err != nil || via == nil || !ProxyOnly(u, via) {
		t.Fatalf("http behind a proxy: via %v, %v", via, err)
	}
	if a := asked(); len(a) != before {
		t.Fatalf("the proxy was asked %q", a[before:])
	}

	login := fakeHTTPProxy(t, "me", "s3cretword")
	addr := strings.TrimPrefix(login.URL, "http://")
	_, via, err = connectOnly(t, With(context.Background(), "http://me:wr0ngword@"+addr), "https://example.com")
	if err == nil {
		t.Fatal("a refused login got through")
	}
	if s := ConnectError(via, err); !strings.Contains(s, "wants a username and password, or turned these away") || strings.Contains(s, "wr0ngword") {
		t.Fatalf("a refused login: %q", s)
	}
	login.Close()
	_, via, err = connectOnly(t, With(context.Background(), "http://me:wr0ngword@"+addr), "https://example.com")
	if err == nil {
		t.Fatal("a proxy that isn't running got through")
	}
	if s := ConnectError(via, err); !strings.Contains(s, "nothing answers at "+addr) || strings.Contains(s, "wr0ngword") {
		t.Fatalf("a proxy that isn't running: %q", s)
	}
}

// A certificate that isn't the host's is the host's failure, and one that
// is not trusted no connection a request could use.
func TestConnectChecksTheCertificate(t *testing.T) {
	clearProxyEnv(t)
	h := newSilentHost(t, "tcp4", "127.0.0.1:0")
	connectTLS = nil
	_, via, err := connectOnly(t, context.Background(), "https://"+h.addr)
	if err == nil {
		t.Fatal("a certificate no root signed was taken")
	}
	if s := ConnectError(via, err); !strings.Contains(s, "certificate") {
		t.Fatalf("an untrusted certificate: %q", s)
	}
	// and with the leave a provider's user gave, taken as a request takes it
	if _, _, err := connectOnly(t, WithUncheckedTLS(context.Background(), "https://"+h.addr), "https://"+h.addr); err != nil {
		t.Fatalf("a host whose certificate isn't checked: %v", err)
	}
}

// A failover group's members are tried in turn, as a request tries them,
// and a remote's addresses are, with none of them asked to prove itself.
func TestConnectTriesEachWay(t *testing.T) {
	// a group's health and its log, put back after
	newGroupWorld(t, settings.ProxyInOrder, newGroupProxy(t, "a", 0))
	h := newSilentHost(t, "tcp4", "127.0.0.1:0")
	p, _ := connectVia(t, h.addr)
	gone := newGroupProxy(t, "gone", 0)
	gone.Close()
	if err := settings.Save(settings.Settings{Proxies: []settings.NamedProxy{
		{ID: "pxone", Name: "One", URL: gone.URL}, {ID: "pxtwo", Name: "Two", URL: p.URL},
		{ID: "pxgrp", Name: "Group", Members: []string{"pxone", "pxtwo"}, Mode: settings.ProxyInOrder},
	}}); err != nil {
		t.Fatal(err)
	}
	_, via, err := connectOnly(t, With(context.Background(), settings.ProxyRef("pxgrp")), "https://example.com")
	if err != nil || via == nil || via.String() != p.URL {
		t.Fatalf("a group whose first member is gone: via %v, %v", via, err)
	}

	dead, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "https://" + dead.Addr().String()
	dead.Close()
	ctx := WithFailover(context.Background(), down, "https://"+h.addr)
	ctx = WithVouch(ctx, func(context.Context, *url.URL, func(*http.Request) (*http.Response, error)) (string, bool) {
		t.Error("an address was asked to prove itself")
		return "", false
	})
	if _, _, err := connectOnly(t, ctx, down); err != nil {
		t.Fatalf("a remote whose second address answers: %v", err)
	}
	if n, b := h.said(t); n != 2 || b != "" {
		t.Fatalf("TLS made %d times, then %q sent: want twice, and nothing", n, b)
	}
}

// Nothing listening is an error naming no proxy, and one that takes the
// connection and never says a word ends with the time given it.
func TestConnectFailures(t *testing.T) {
	clearProxyEnv(t)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, via, err := connectOnly(t, ctx, "https://"+addr)
	if err == nil {
		t.Fatal("a host that never began TLS was reached")
	}
	if s := ConnectError(via, err); s != "no answer in time" {
		t.Fatalf("a silent host: %q", s)
	}
	ln.Close()
	_, via, err = connectOnly(t, context.Background(), "https://"+addr)
	if err == nil {
		t.Fatal("a port nothing listens on was reached")
	}
	if s := ConnectError(via, err); via != nil || !refused(s) {
		t.Fatalf("a refused connection: via %v, %q", via, s)
	}
}
