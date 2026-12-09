package gateway

import (
	"net"
	"net/netip"
	"sync"
	"time"
)

// ownAddrsFresh is how long a read of this computer's addresses answers
// for. Each request from an address that isn't loopback (a computer the
// gateway is shared with, an agent calling the address MAGPIE_ADDR names)
// asked the system for every interface's addresses again, once or more:
// on macOS a dump of the routing table, ~5 ms of CPU a request, a third
// of all a 2 MB request cost. An address added or dropped is seen within
// this long.
const ownAddrsFresh = time.Second

var (
	interfaceAddrs = net.InterfaceAddrs // the tests count the reads
	ownAddrsClock  = time.Now

	ownAddrsRead struct {
		sync.Mutex
		at    time.Time
		addrs []netip.Addr
	}
)

// ownAddrs is this computer's interface addresses, unmapped, as read at
// most ownAddrsFresh ago: none when the read failed, as before. The
// slice is shared, never written.
func ownAddrs() []netip.Addr {
	ownAddrsRead.Lock()
	defer ownAddrsRead.Unlock()
	now := ownAddrsClock()
	if at := ownAddrsRead.at; !at.IsZero() && !now.Before(at) && now.Sub(at) < ownAddrsFresh {
		return ownAddrsRead.addrs
	}
	var addrs []netip.Addr
	if list, err := interfaceAddrs(); err == nil {
		for _, ia := range list {
			if n, ok := ia.(*net.IPNet); ok {
				if b, ok := netip.AddrFromSlice(n.IP); ok {
					addrs = append(addrs, b.Unmap())
				}
			}
		}
	}
	ownAddrsRead.at, ownAddrsRead.addrs = now, addrs
	return addrs
}
