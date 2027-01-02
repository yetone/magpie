package gateway

import (
	"net/http"
	"net/netip"
	"strings"
)

// fwdHeaders are the forwarding headers that name the client a proxy
// passed on, in the order forwardedFor reads them: the ones a proxy writes
// whole (Cloudflare's, Akamai's, nginx's X-Real-IP) before the lists a
// client can begin itself (X-Forwarded-For, Forwarded).
var fwdHeaders = []string{"Cf-Connecting-Ip", "True-Client-Ip", "X-Real-Ip", "X-Forwarded-For", "Forwarded"}

// forwardedFor is the address a proxy says r came from, for showing beside
// the proxy's own (peer): magpie in a cluster behind an ingress saw every
// client as the ingress's pod, named by the cluster's DNS (justforlxz on
// X). It is the first of fwdHeaders that names an address, the left-most
// entry of a list.
//
// Anyone can write these headers, so the address is only ever shown, and
// shown as the proxy's word. Nothing that lets a request in, limits it or
// tells callers apart reads it: the allow list, lanGuard, proxied and the
// rate and dictionary keys judge the connection's own address (peerAddr),
// and the address is never looked up (clientNames), so a request can't
// make magpie ask the network about an address it chose. A caller known to
// hold its key is told from a guesser behind the same proxy by all of these
// headers together (fwdChain), never by this one address.
//
// "" when no header names an address, or it names peer itself (magpie
// web's page port passes a loopback client on as X-Forwarded-For), or a
// loopback address beside a loopback peer.
func forwardedFor(r *http.Request, peer netip.Addr) string {
	for _, h := range fwdHeaders {
		v := r.Header.Get(h)
		if v == "" {
			continue
		}
		var a netip.Addr
		var ok bool
		if h == "Forwarded" {
			a, ok = forwardedParam(v)
		} else {
			first, _, _ := strings.Cut(v, ",")
			a, ok = fwdAddr(first)
		}
		if !ok {
			continue
		}
		if a == peer || a.IsLoopback() && peer.IsLoopback() {
			return ""
		}
		return a.String()
	}
	return ""
}

// forwardedParam is the for= of a Forwarded header's first element (RFC
// 7239): `for=192.0.2.60;proto=http, for="[2001:db8::17]:4711"` is
// 192.0.2.60. An obfuscated or "unknown" node names no address.
func forwardedParam(v string) (netip.Addr, bool) {
	first, _, _ := strings.Cut(v, ",")
	for p := range strings.SplitSeq(first, ";") {
		k, val, ok := strings.Cut(strings.TrimSpace(p), "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "for") {
			return fwdAddr(val)
		}
	}
	return netip.Addr{}, false
}

// fwdAddr reads one forwarded node as an address: "203.0.113.5",
// "203.0.113.5:4711", "2001:db8::1", "[2001:db8::1]:4711", quoted or not.
// Its zone is dropped and a v4-mapped v6 address read as v4.
func fwdAddr(s string) (netip.Addr, bool) {
	s = strings.Trim(strings.TrimSpace(s), `"`)
	if len(s) > 64 { // the longest address with a port and zone is shorter
		return netip.Addr{}, false
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.WithZone("").Unmap(), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().WithZone("").Unmap(), true
	}
	if a, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")); err == nil {
		return a.WithZone("").Unmap(), true
	}
	return netip.Addr{}, false
}

// fwdChain is all the forwarding headers of r say, each address without the
// port it came from, which changes from one connection to the next. A client
// can write the start of a list and a header its proxy doesn't know, but not
// what the proxy adds to the end, so two clients of a proxy that says
// anything never read the same (knownID).
func fwdChain(r *http.Request) string {
	var b strings.Builder
	for _, h := range fwdHeaders {
		for _, v := range r.Header.Values(h) {
			b.WriteString(h)
			for e := range strings.SplitSeq(v, ",") {
				a, ok := fwdAddr(e)
				if h == "Forwarded" {
					a, ok = forwardedParam(e)
				}
				b.WriteByte(0)
				if ok {
					b.WriteString(a.String())
				} else {
					b.WriteString(strings.TrimSpace(e))
				}
			}
			b.WriteByte(1)
		}
	}
	return b.String()
}

// clientFwd is forwardedFor for r's usage row and log lines: "" when r's
// connection has no address.
func clientFwd(r *http.Request) string {
	a, ok := peerAddr(r)
	if !ok || !a.IsValid() {
		return ""
	}
	return forwardedFor(r, a)
}

// PeerText names who sent r in a log line: its connection's address, and
// beside it the client a proxy says it passed on, marked as the proxy's
// word ("10.42.0.7:51234, forwarded for 203.0.113.5"). Only for reading.
func PeerText(r *http.Request) string {
	if f := clientFwd(r); f != "" {
		return r.RemoteAddr + ", forwarded for " + f
	}
	return r.RemoteAddr
}
