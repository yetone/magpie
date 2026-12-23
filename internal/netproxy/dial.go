package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/netguard"
)

// dialTCP connects to addr, wait at most, 0 for as long as ctx: unless
// the process holds its connections elsewhere (netguard.Hold).
func dialTCP(ctx context.Context, wait time.Duration, addr string) (net.Conn, error) {
	if err := netguard.Held(addr); err != nil {
		return nil, err
	}
	return (&net.Dialer{Timeout: wait}).DialContext(ctx, "tcp", addr)
}

// held has t dial only what the process lets it (netguard.Hold), asked at
// each dial, of the address it goes to: a proxy's, or a place of a rule's
// (resolveTLS), as well as a vendor's. A dial that isn't a net.Dialer's own
// is left as it is: a test's, which takes a vendor's name to its server.
func held(t *http.Transport) {
	dial := t.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	} else if reflect.ValueOf(dial).Pointer() != dialerDial {
		return
	}
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if err := netguard.Held(addr); err != nil {
			return nil, err
		}
		return dial(ctx, network, addr)
	}
}

// dialerDial is the code of every net.Dialer's DialContext, the one of
// http.DefaultTransport and its clones among them.
var dialerDial = reflect.ValueOf((&net.Dialer{}).DialContext).Pointer()

// DialVia opens a TCP connection to addr (host:port) through the proxy p,
// for what isn't an HTTP request: a SOCKS5 proxy is asked as DialSOCKS
// does, an HTTP one with CONNECT, its login sent when its address has one.
// nil is no proxy.
func DialVia(ctx context.Context, p *url.URL, addr string) (net.Conn, error) {
	if p == nil {
		return dialTCP(ctx, 15*time.Second, addr)
	}
	if IsSOCKS(p) {
		return DialSOCKS(ctx, p, addr)
	}
	port := map[string]string{"http": "80", "https": "443"}[p.Scheme]
	if port == "" {
		return nil, fmt.Errorf("proxy %s: a %q proxy can't carry a connection", p.Host, p.Scheme)
	}
	proxy := p.Host
	if p.Port() == "" {
		proxy = net.JoinHostPort(p.Hostname(), port)
	}
	fail := func(err error) error { return fmt.Errorf("proxy connect tcp %s->%s: %w", proxy, addr, err) }
	c, err := dialTCP(ctx, 15*time.Second, proxy)
	if err != nil {
		return nil, fail(err)
	}
	if p.Scheme == "https" {
		c = tls.Client(c, &tls.Config{ServerName: p.Hostname(), NextProtos: []string{"http/1.1"}})
	}
	// a proxy that says nothing is given up with ctx
	defer context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Unix(1, 0)) })()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	conn, err := connect(c, p.User, addr)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		c.Close()
		return nil, fail(err)
	}
	_ = c.SetDeadline(time.Time{})
	return conn, nil
}

// connect asks the HTTP proxy at the other end of c for addr.
func connect(c net.Conn, user *url.Userinfo, addr string) (net.Conn, error) {
	ask := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	if user != nil {
		pass, _ := user.Password()
		ask += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(user.Username()+":"+pass)) + "\r\n"
	}
	if _, err := io.WriteString(c, ask+"\r\n"); err != nil {
		return nil, err
	}
	br := bufio.NewReader(c)
	res, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the proxy answered %s", strings.TrimSpace(res.Status))
	}
	if br.Buffered() > 0 { // the far side spoke first
		return heard{c, br}, nil
	}
	return c, nil
}

// heard is a connection some of which was read already.
type heard struct {
	net.Conn
	r io.Reader
}

func (h heard) Read(p []byte) (int, error) { return h.r.Read(p) }
