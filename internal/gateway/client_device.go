package gateway

import "net/netip"

// ClientName is what the gateway knows of the computer at addr, a
// caller's address as the usage log keeps it (usage.Record.ClientIP):
// the name a lookup has found for it, "" while none is (a lookup starts,
// as for the Routing page's agent nodes, clientOf), and whether the
// address is this computer's own (loopback, or an address of one of its
// interfaces), whose calls are no other computer's. An address that
// can't be read is neither.
func ClientName(addr string) (name string, own bool) {
	a, err := netip.ParseAddr(addr)
	if err != nil {
		return "", false
	}
	a = a.Unmap()
	if a.IsLoopback() || a.IsUnspecified() || ownAddr(a) {
		return "", true
	}
	return clientNames.of(a), false
}
