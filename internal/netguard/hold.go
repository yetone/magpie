package netguard

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
)

var hold atomic.Pointer[func(addr string) error]

// Hold keeps this process's own connections where refuse says: an address
// (a host:port, or a host about to be looked up) it answers an error for
// is not dialled and that error is what its caller gets. Nothing in magpie
// calls it. testenv.Offline does, so no test reaches a vendor: a
// transport's dialer can be swapped in http.DefaultTransport only for the
// transports cloned from it afterwards, and the gateway's to the vendors
// aren't, nor is one a package makes as it loads (#11244). It returns the
// function that puts back what was there.
func Hold(refuse func(addr string) error) (undo func()) {
	was := hold.Load()
	if refuse == nil {
		hold.Store(nil)
	} else {
		hold.Store(&refuse)
	}
	return func() { hold.Store(was) }
}

// Held is what Hold refuses addr with, nil for an address it lets by and
// whenever nothing is held.
func Held(addr string) error {
	if f := hold.Load(); f != nil {
		return (*f)(addr)
	}
	return nil
}

// HeldAddrPort is Held for a packet's address, spelled out only where
// something is held: it is asked once a packet.
func HeldAddrPort(at netip.AddrPort) error {
	if hold.Load() == nil {
		return nil
	}
	return Held(at.String())
}

// Dial is dial (nil: a plain net.Dialer's) without the addresses Hold
// refuses, for a connection of magpie's own. A transport given it speaks
// HTTP/2 only with ForceAttemptHTTP2, as with any dial but its default.
func Dial(dial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if err := Held(addr); err != nil {
			return nil, err
		}
		return dial(ctx, network, addr)
	}
}

// LookupIPAddr asks the system's resolver for host's addresses, unless
// Hold refuses the name; one that is an address already asks nobody.
func LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	if _, err := netip.ParseAddr(host); err != nil {
		if err := Held(host); err != nil {
			return nil, err
		}
	}
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}
