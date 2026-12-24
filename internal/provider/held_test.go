package provider

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
)

// The search for a remote magpie that moved dials every neighbour it
// lists, so it asks netguard.Hold about each.
func TestNeighboursHeld(t *testing.T) {
	asked := make(chan string, 2)
	t.Cleanup(netguard.Hold(func(addr string) error { asked <- addr; return errors.New("held here") }))
	ats := []string{"a.invalid:3425", "b.invalid:3425"}
	if got := dialable(context.Background(), ats); len(got) != 0 {
		t.Fatalf("dialled %v", got)
	}
	close(asked)
	var got []string
	for a := range asked {
		got = append(got, a)
	}
	slices.Sort(got)
	if !slices.Equal(got, ats) {
		t.Errorf("asked about %v, want %v", got, ats)
	}
}

// So does each name provider looks up, and an address its own clients dial:
// one made as the package loads has the dial from before any hold.
func TestLookupsHeld(t *testing.T) {
	no := errors.New("held here")
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return no }))
	ctx := context.Background()
	plain := func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("dialled") }
	for name, c := range map[string]struct {
		addr string
		ask  func() error
	}{
		"a remote's name": {"remote.invalid", func() error { _, err := vouchLookup(ctx, "remote.invalid"); return err }},
		"an icon's site":  {"site.invalid", func() error { _, err := publicDial(ctx, plain, "tcp", "site.invalid:443"); return err }},
		// the name can't be judged: the proxy is asked for it, and held itself
		"an icon's site behind a proxy": {"site.invalid", func() error { return errors.Join(publicHost(ctx, "site.invalid"), no) }},
		"an icon's address": {"8.8.8.8:443", func() error {
			_, err := guardClient().Transport.(*http.Transport).DialContext(ctx, "tcp", "8.8.8.8:443")
			return err
		}},
		"a remote's proof": {"remote.invalid:3425", func() error { _, err := proveClient.Get("http://remote.invalid:3425/"); return err }},
	} {
		asked = nil
		if err := c.ask(); !errors.Is(err, no) {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(asked, []string{c.addr}) {
			t.Errorf("%s: asked about %q, want %s", name, asked, c.addr)
		}
	}
}
