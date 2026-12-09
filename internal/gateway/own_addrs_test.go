package gateway

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

// heldOwnAddrs runs the test with ownAddrs' clock held at what *now says
// and its reads counted, from an empty cache, and puts both back after.
func heldOwnAddrs(t *testing.T, read func() ([]net.Addr, error)) (now *time.Time, reads *int) {
	t.Helper()
	oldRead, oldClock := interfaceAddrs, ownAddrsClock
	now, reads = new(time.Time), new(int)
	*now = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	interfaceAddrs = func() ([]net.Addr, error) { *reads++; return read() }
	ownAddrsClock = func() time.Time { return *now }
	reset := func() {
		ownAddrsRead.Lock()
		ownAddrsRead.at, ownAddrsRead.addrs = time.Time{}, nil
		ownAddrsRead.Unlock()
	}
	reset()
	t.Cleanup(func() { interfaceAddrs, ownAddrsClock = oldRead, oldClock; reset() })
	return now, reads
}

// This computer's addresses are asked of the system once a second at
// most, however many requests from another address come in, and an
// address it gains is seen once that second is up.
func TestOwnAddrsReadOncePerSecond(t *testing.T) {
	lan := &net.IPNet{IP: net.ParseIP("192.168.50.7"), Mask: net.CIDRMask(24, 32)}
	addrs := []net.Addr{lan}
	now, reads := heldOwnAddrs(t, func() ([]net.Addr, error) { return addrs, nil })
	mine, other := netip.MustParseAddr("192.168.50.7"), netip.MustParseAddr("192.168.50.8")
	for range 1000 {
		if !ownAddr(mine) || ownAddr(other) {
			t.Fatal("wrong answer from the first read")
		}
	}
	if *reads != 1 {
		t.Fatalf("%d reads for 1000 asks in one instant", *reads)
	}
	addrs = append(addrs, &net.IPNet{IP: net.ParseIP("192.168.50.8"), Mask: net.CIDRMask(24, 32)})
	*now = now.Add(ownAddrsFresh - time.Millisecond)
	if ownAddr(other) || *reads != 1 {
		t.Fatalf("read again inside the second (%d reads)", *reads)
	}
	*now = now.Add(time.Millisecond)
	if !ownAddr(other) || *reads != 2 {
		t.Fatalf("an address gained isn't seen after the second (%d reads)", *reads)
	}
	// a clock set back reads again rather than trusting a read from the future
	*now = now.Add(-time.Hour)
	if ownAddr(other); *reads != 3 {
		t.Fatalf("a clock set back kept the read (%d reads)", *reads)
	}
	// ownIP and the IPv4-in-IPv6 form of an address read the same list
	if !ownIP(net.ParseIP("192.168.50.8")) || !ownIP(net.ParseIP("192.168.50.8").To4()) || ownIP(net.ParseIP("10.0.0.1")) || *reads != 3 {
		t.Fatalf("ownIP disagrees, or read again (%d reads)", *reads)
	}
}

// A failed read is none of this computer's, as it was, and is asked again
// after the second like any other.
func TestOwnAddrsFailedRead(t *testing.T) {
	fail := true
	now, reads := heldOwnAddrs(t, func() ([]net.Addr, error) {
		if fail {
			return nil, errors.New("no")
		}
		return []net.Addr{&net.IPNet{IP: net.ParseIP("10.1.2.3"), Mask: net.CIDRMask(8, 32)}}, nil
	})
	if ownAddr(netip.MustParseAddr("10.1.2.3")) {
		t.Fatal("a failed read counted an address as this computer's")
	}
	fail = false
	*now = now.Add(ownAddrsFresh)
	if !ownAddr(netip.MustParseAddr("10.1.2.3")) || *reads != 2 {
		t.Fatalf("not read again after a failure (%d reads)", *reads)
	}
}

// ownAddrsUncached is ownAddr as it was: the interfaces read on each ask.
func ownAddrsUncached(a netip.Addr) bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, ia := range addrs {
		if n, ok := ia.(*net.IPNet); ok {
			if b, ok := netip.AddrFromSlice(n.IP); ok && b.Unmap() == a {
				return true
			}
		}
	}
	return false
}

// On this computer's real interfaces, every address of its own, and ones
// of others, read as they did.
func TestOwnAddrsAsRead(t *testing.T) {
	heldOwnAddrs(t, net.InterfaceAddrs)
	list, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip(err)
	}
	asks := []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}
	for _, ia := range list {
		if n, ok := ia.(*net.IPNet); ok {
			if b, ok := netip.AddrFromSlice(n.IP); ok {
				asks = append(asks, b.Unmap(), b.Unmap().Next())
			}
		}
	}
	for _, a := range asks {
		if got, want := ownAddr(a), ownAddrsUncached(a); got != want {
			t.Errorf("%s: %v, read on each ask %v", a, got, want)
		}
	}
}

func BenchmarkOwnAddr(b *testing.B) {
	a := netip.MustParseAddr("192.0.2.1")
	b.Run("cached", func(b *testing.B) {
		for b.Loop() {
			ownAddr(a)
		}
	})
	b.Run("uncached", func(b *testing.B) {
		for b.Loop() {
			ownAddrsUncached(a)
		}
	})
}
