package agent

import (
	"net"
	"testing"
)

// Windows' address at the edge of its adapter's network (the network's
// own, host bits all zero, or its broadcast) is never a via: a TUN
// adapter's 192.18.0.0/30 is one. One on a /31 or /32 has no such edge.
func TestWSLViaNeverANetworksEdge(t *testing.T) {
	for cidr, want := range map[string]bool{
		"192.18.0.0/30":    false,
		"192.18.0.3/30":    false,
		"192.168.1.0/24":   false,
		"192.168.1.255/24": false,
		"192.168.1.20/24":  true,
		"10.0.0.0/31":      true,
		"192.18.0.0/32":    true,
		"198.18.0.1/30":    false, // fake-ip (wslViaFits)
	} {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		old := wslWinNets
		wslWinNets = func() []*net.IPNet { return []*net.IPNet{n} }
		if got := wslViaFits(ip.String()); got != want {
			t.Errorf("%s: fits %v", cidr, got)
		}
		wslWinNets = old
	}
}
