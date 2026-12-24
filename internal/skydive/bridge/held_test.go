package bridge

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/skydive/relay"
)

// Every way out of a Bridge asks netguard.Hold: ChatGPT's addresses over
// UDP and TCP, and a packet to whoever a client says it is reached at.
func TestWaysHeld(t *testing.T) {
	no := errors.New("held here")
	var asked []string
	hold := netguard.Hold(func(addr string) error { asked = append(asked, addr); return no })
	t.Cleanup(hold)
	udp, err := listenEverywhere()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { udp.each(func(c *net.UDPConn) { c.Close() }) })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	b := &Bridge{ctx: ctx, udp: udp}
	b.reach([]relay.Far{{Addr: "198.18.0.9:3478"}})
	if len(b.fars) != 0 {
		t.Errorf("%d ways to an address that is held", len(b.fars))
	}
	if err := b.stream(&far{Far: relay.Far{TCP: true, Addr: "198.18.0.9:443"}}); !errors.Is(err, no) {
		t.Errorf("over TCP: %v", err)
	}
	if want := []string{"198.18.0.9:3478", "198.18.0.9:443"}; !slices.Equal(asked, want) {
		t.Errorf("asked about %q, want %q", asked, want)
	}

	// a door's packet, to a socket that would hear it
	to, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { to.Close() })
	d, err := openDoor(netip.MustParseAddr("127.0.0.1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.conn.Close() })
	at := to.LocalAddr()
	say := func(p string) {
		t.Helper()
		if _, err := d.checks.WriteTo([]byte(p), at); err != nil {
			t.Fatal(err)
		}
	}
	asked = nil
	say("held")
	if !slices.Equal(asked, []string{at.String()}) {
		t.Errorf("a client: asked about %q", asked)
	}
	hold()
	say("let by")
	buf := make([]byte, 64)
	to.SetReadDeadline(time.Now().Add(30 * time.Second))
	if n, _, err := to.ReadFrom(buf); err != nil || string(buf[:n]) != "let by" {
		t.Errorf("the first packet a client heard: %q, %v", buf[:n], err)
	}
}
