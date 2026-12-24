package netproxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netguard"
)

// Every connection netproxy opens asks netguard.Hold first: a transport's
// made before the hold was set too, and each way a proxy is reached.
func TestHeldDials(t *testing.T) {
	made, cloned := Dispatch(&http.Transport{Proxy: Func}), Dispatch(&http.Transport{Proxy: Func, DialContext: (&net.Dialer{Timeout: time.Second}).DialContext})
	own := errors.New("the test's own")
	mine := Dispatch(&http.Transport{Proxy: Func, DialContext: func(context.Context, string, string) (net.Conn, error) { return nil, own }})
	no := errors.New("held here")
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return no }))
	ctx := context.Background()
	get := func(rt http.RoundTripper) error {
		req, _ := http.NewRequest(http.MethodGet, "http://vendor.invalid/", nil)
		resp, err := rt.RoundTrip(req)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	if err := get(mine); !errors.Is(err, own) {
		t.Errorf("a dial that takes the name to a test's server: %v", err)
	}
	socks, plain := &url.URL{Scheme: "socks5", Host: "proxy.invalid:1080"}, &url.URL{Scheme: "http", Host: "proxy.invalid:8080"}
	for name, c := range map[string]struct {
		addr string
		dial func() error
	}{
		"a transport": {"vendor.invalid:80", func() error { return get(made) }},
		"one with http.DefaultTransport's own dial": {"vendor.invalid:80", func() error { return get(cloned) }},
		"Connect": {"vendor.invalid:80", func() error {
			_, err := Connect(ctx, &url.URL{Scheme: "http", Host: "vendor.invalid"})
			return err
		}},
		"no proxy": {"vendor.invalid:443", func() error { _, err := DialVia(ctx, nil, "vendor.invalid:443"); return err }},
		"an HTTP proxy": {"proxy.invalid:8080", func() error {
			_, err := DialVia(ctx, plain, "vendor.invalid:443")
			return err
		}},
		"a SOCKS proxy":     {"proxy.invalid:1080", func() error { _, err := DialSOCKS(ctx, socks, "vendor.invalid:443"); return err }},
		"a proxy's turn":    {"proxy.invalid:8080", func() error { _, err := groupDial(ctx, "tcp", "proxy.invalid:8080"); return err }},
		"a rule's name":     {"vendor.invalid", func() error { _, err := lookupHost(ctx, "vendor.invalid"); return err }},
		"a name on the LAN": {"nas.invalid", func() error { _, err := lanLookup(ctx, "nas.invalid"); return err }},
	} {
		asked = nil
		if err := c.dial(); !errors.Is(err, no) {
			t.Errorf("%s: %v", name, err)
		}
		if len(asked) == 0 || asked[0] != c.addr {
			t.Errorf("%s asked about %q, want %s", name, asked, c.addr)
		}
	}
}
