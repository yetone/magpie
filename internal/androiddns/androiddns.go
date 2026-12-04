// Package androiddns makes Go's own resolver work on Android, which has no
// /etc/resolv.conf (#2872).
//
// A build without cgo, as every magpie terminal build is, resolves names
// with Go's own resolver. It reads /etc/resolv.conf and, finding none,
// asks 127.0.0.1:53 and [::1]:53, where nothing listens on Android: every
// lookup failed with "connection refused", in Termux and in any other
// Android process, so magpie reached no vendor.
//
// Android's own lookups go to netd, through its dnsproxyd socket, which
// follows the network the device is on: its DNS servers, a VPN's, Private
// DNS. Install sends a query Go aimed at those two made-up addresses to netd
// first, and to the servers Termux's resolv.conf names after it, so a
// network that drops plain DNS to a public server still resolves as every
// app on the phone does. A query for any other address is dialled as Go
// asked it, so a machine with a resolv.conf of its own resolves as before.
package androiddns

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strings"
)

// maxServers is how many name servers Go's resolver takes from a
// resolv.conf, and so how many are read here.
const maxServers = 3

// fallbacks are the addresses Go's resolver asks when it finds no
// resolv.conf, in its own order (net's defaultNS).
var fallbacks = []string{"127.0.0.1:53", "[::1]:53"}

// Servers is the name servers of the first of paths that names one, in the
// form Go's resolver asks them (host:port), or none when no file there
// names one.
func Servers(paths ...string) []string {
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if servers := serversIn(string(b)); len(servers) > 0 {
			return servers
		}
	}
	return nil
}

// serversIn is the nameserver lines of a resolv.conf. A comment, an
// option, a line without an address and an address that doesn't parse are
// skipped, as Go's own reader skips them.
func serversIn(conf string) []string {
	var servers []string
	for _, line := range strings.Split(conf, "\n") {
		f := strings.Fields(line)
		if len(servers) >= maxServers || len(f) < 2 || f[0] != "nameserver" {
			continue
		}
		// Only an address: a name there would itself need a lookup.
		if addr, err := netip.ParseAddr(f[1]); err == nil {
			servers = append(servers, net.JoinHostPort(addr.String(), "53"))
		}
	}
	return servers
}

// Dial is a net.Resolver.Dial that answers a query Go aimed at one of its
// fallbacks from what Android resolves with: netd's socket at netd (""
// when there is none), then servers, the name servers of a resolv.conf. Go
// tries its two fallbacks in turn, so the first goes to netd and the second
// to the first server; with only one of them, both go to it. netd answers
// a failure it can't explain with SERVFAIL, which sends Go on to the next.
// A query for any other address is dialled as Go asked it.
func Dial(netd string, servers []string) func(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		switch to := upstreamFor(netd, servers, address); {
		case to == "":
			return d.DialContext(ctx, network, address)
		case to == netd:
			return dialNetd(ctx, netd)
		default:
			return d.DialContext(ctx, network, to)
		}
	}
}

// dialFor is the resolver's Dial for this machine, nil to leave it as it
// is: when goConf, the file Go reads, names a server, its resolver asks that
// one; off Android there is no netd and no Termux to ask instead.
func dialFor(goConf string, android bool, termuxConf string) func(ctx context.Context, network, address string) (net.Conn, error) {
	if !android || len(Servers(goConf)) > 0 {
		return nil
	}
	var servers []string
	if termuxConf != "" {
		servers = Servers(termuxConf)
	}
	return Dial(NetdSocket, servers)
}

// upstreamFor is what a query for address is answered from: netd's socket
// or a server's host:port, "" for an address that isn't one of Go's
// fallbacks or when there is nothing to answer it from.
func upstreamFor(netd string, servers []string, address string) string {
	var upstreams []string
	if netd != "" {
		upstreams = append(upstreams, netd)
	}
	upstreams = append(upstreams, servers...)
	if len(upstreams) == 0 {
		return ""
	}
	for i, f := range fallbacks {
		if address != f {
			continue
		}
		if i < len(upstreams) {
			return upstreams[i]
		}
		return upstreams[0]
	}
	return ""
}
