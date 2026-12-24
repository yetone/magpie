package gateway

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netguard"
)

// What the gateway looks up by itself asks netguard.Hold: the resolver of
// the machine the tests run on answers none of them.
func TestLookupsHeld(t *testing.T) {
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return errors.New("held here") }))
	t.Setenv("LAZYCAT_APP_DOMAIN", "magpie.box.heiyu.space")
	a := netip.MustParseAddr("198.18.0.9")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for name, c := range map[string]struct {
		addr string
		ask  func() bool
	}{
		"a client's name":  {"198.18.0.9", func() bool { return lookClientName(ctx, a) != "" }},
		"its name by mDNS": {"198.18.0.9:5353", func() bool { return mdnsName(ctx, a) != "" }},
		"another magpie's address": {"other.invalid", func() bool {
			return sameAddr(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3425}, "other.invalid:3425")
		}},
		"LazyCat's box": {"box.invalid", func() bool { return (&cachedLookup{name: "box.invalid"}).get() != nil }},
	} {
		asked = nil
		if c.ask() {
			t.Errorf("%s: answered", name)
		}
		if !slices.Equal(asked, []string{c.addr}) {
			t.Errorf("%s: asked about %q, want %s", name, asked, c.addr)
		}
	}
}
