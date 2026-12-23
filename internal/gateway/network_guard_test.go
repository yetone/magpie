package gateway

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
)

// Whatever the gateway opens for itself is refused before it leaves this
// computer in a test: its own transports to the vendors are made without
// http.DefaultTransport, so testenv's guard on that one alone let a test
// with a provider at a vendor's real address reach the vendor (#11244).
// The names are under .invalid, which nothing answers for: a guard with a
// hole says "no such host" here instead of asking anyone.
func TestNoConnectionLeavesThisComputer(t *testing.T) {
	const refused = "tests stay off the network"
	up, ok := upstreamTransport().(drawsApart)
	if !ok {
		t.Fatalf("the gateway's transport is a %T", upstreamTransport())
	}
	try := func(name string, rt http.RoundTripper, u, via, host string) {
		t.Helper()
		ctx := context.Background()
		if via != "" {
			ctx = netproxy.With(ctx, via)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req)
		if err == nil {
			resp.Body.Close()
		}
		if err == nil || !strings.Contains(err.Error(), refused) || !strings.Contains(err.Error(), host) {
			t.Errorf("%s, %s by proxy %q: %v", name, u, via, err)
		}
	}
	proxies, urls := []string{"http://proxy.invalid:8080", "socks5://proxy.invalid:1080"}, []string{"https://vendor.invalid/v1/models", "http://vendor.invalid/v1/models"}
	for name, rt := range map[string]http.RoundTripper{
		"any": up.any, "draws": up.draws, "openAIImages": up.openAIImages, "uploads": up.uploads,
		"the whole": up, "a relayed MCP server": mcpClient.Transport, "WorkBuddy's config": wbConfigClient.Transport,
	} {
		for _, u := range urls {
			try(name, rt, u, "", "vendor.invalid")
			for _, via := range proxies {
				try(name, rt, u, via, "proxy.invalid")
			}
		}
	}
	// a URL's download looks the name up itself first, whatever the proxy
	for _, u := range urls {
		for _, via := range append(proxies, "") {
			try("a URL's download", publicClient.Transport, u, via, "vendor.invalid")
		}
	}
	if err := dialHost(context.Background(), "vendor.invalid:443"); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("the offline check: %v", err)
	}
	if err := reachDial(context.Background(), "vendor.invalid:443"); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("the LAN check: %v", err)
	}
	if _, err := lookupIP(context.Background(), "vendor.invalid"); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("a name's lookup: %v", err)
	}
	// its dial, the name looked up: gone already, so nothing is sent even
	// where the guard has a hole
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dialPinned(gone, privateDialer, "tcp", "8.8.8.8:443"); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("an address's dial: %v", err)
	}
	was := lookupIP
	t.Cleanup(func() { lookupIP = was })
	lookupIP = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	for _, u := range urls {
		for _, via := range proxies {
			try("a URL's download, its name looked up", publicClient.Transport, u, via, "proxy.invalid")
		}
	}
}
