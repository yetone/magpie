package bridge

import (
	"net"
	"testing"
)

// What ChatGPT sends reaches the Bridge, whatever else on this computer
// waits for packets on one of its addresses: macOS would give both one port,
// and the packets to the other.
func TestPortIsTheBridgesAlone(t *testing.T) {
	held := map[int]bool{}
	for range 1000 {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Skipf("after %d sockets: %v", len(held), err)
		}
		defer c.Close()
		held[c.LocalAddr().(*net.UDPAddr).Port] = true
	}
	for range 300 {
		e, err := listenEverywhere()
		if err != nil {
			t.Fatal(err)
		}
		port := e.to(here).LocalAddr().(*net.UDPAddr).Port
		e.each(func(c *net.UDPConn) { c.Close() })
		if held[port] {
			t.Fatalf("port %d is another's on %s", port, here)
		}
	}
}

// Each address is reached from the socket of its kind.
func TestSocketOfAnAddress(t *testing.T) {
	e, err := listenEverywhere()
	if err != nil {
		t.Fatal(err)
	}
	defer e.each(func(c *net.UDPConn) { c.Close() })
	for _, at := range []string{"127.0.0.1", "::1"} {
		to, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(at)})
		if err != nil {
			t.Logf("%s: %v", at, err)
			continue
		}
		defer to.Close()
		where := to.LocalAddr().(*net.UDPAddr).AddrPort()
		c := e.to(where.Addr().Unmap())
		if c == nil {
			t.Fatalf("nothing reaches %s", at)
		}
		if _, err := c.WriteToUDPAddrPort([]byte("hello"), where); err != nil {
			t.Fatal(err)
		}
		got := make([]byte, 9)
		if n, err := to.Read(got); err != nil || string(got[:n]) != "hello" {
			t.Errorf("%s: %q, %v", at, got[:n], err)
		}
	}
}
