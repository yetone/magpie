package testenv

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/netguard"
)

// Offline keeps a test binary off the network: http.DefaultTransport
// (and so http.DefaultClient, and every transport cloned from it after the
// call) and every connection magpie opens by itself (netguard.Hold: the
// gateway's to its vendors, each transport behind netproxy.Dispatch, the
// ones a package made as it loaded too, and a proxy's) go to this computer
// only — localhost, a name under .localhost, a loopback or unspecified
// address, one of its own interfaces' — and refuse anything else before it
// is looked up, saying so on stderr once per address. A test that wants a
// vendor serves it on loopback and points the request there (an
// httptest.Server, a Transport rewriting the host). Without it the tests
// of internal/gateway and internal/provider asked the real models.dev (its
// catalog, fetched as each plugin host started), api.github.com,
// chatgpt.com and Devin's server.codeium.com with made-up accounts, and a
// plan key with a vendor's real base URL would have its windows read for
// routing (#1016). RunIn calls it, so every package whose TestMain is
// testenv's has it (#11299); a binary started again as a program of its
// own (magpie serve), and a package that isolates itself, call it before
// anything asks.
func Offline() {
	t, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return
	}
	dial := t.DialContext
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	var mu sync.Mutex
	said := map[string]bool{}
	refuse := func(addr string) error {
		if local(addr) {
			return nil
		}
		mu.Lock()
		if !said[addr] {
			said[addr] = true
			fmt.Fprintf(os.Stderr, "testenv: a test asked %s, refused: tests stay off the network\n", addr)
		}
		mu.Unlock()
		return fmt.Errorf("testenv: %s is not this computer; tests stay off the network", addr)
	}
	netguard.Hold(refuse)
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if err := refuse(addr); err != nil {
			return nil, err
		}
		return dial(ctx, network, addr)
	}
}

// interfaceAddrs are this computer's own addresses, asked each time: they
// come and go with its networks.
var interfaceAddrs = net.InterfaceAddrs

// local says addr, a host:port or a host alone, is this computer, without
// looking it up. An address of its own interfaces is: a test of a LAN or a
// peer serves there, and the connection never leaves. The rest of that
// network isn't, nor is a link-local address with its zone, which another
// computer may have too.
func local(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	addrs, _ := interfaceAddrs()
	return slices.ContainsFunc(addrs, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.Equal(ip)
	})
}
