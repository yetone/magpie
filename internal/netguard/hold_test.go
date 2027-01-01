package netguard

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
)

// withNoHold lifts the hold testenv puts on the package's tests, for a test of
// what goes on without one: that test must open no real connection.
func withNoHold(t *testing.T) {
	t.Helper()
	t.Cleanup(Hold(nil))
}

// AllocsPerRun counts a call's allocations. TestMain, outside the package,
// makes it testenv.AllocsPerRun, which waits out the stand-ins' warm-ups:
// testenv imports netguard, so no file in the package can import it
// (#12122).
var AllocsPerRun = testing.AllocsPerRun

func TestHold(t *testing.T) {
	withNoHold(t)
	if err := Held("api.openai.com:443"); err != nil {
		t.Fatalf("held by nothing: %v", err)
	}
	no := errors.New("no")
	undo := Hold(func(addr string) error {
		if addr == "127.0.0.1:1" {
			return nil
		}
		return no
	})
	if err := Held("127.0.0.1:1"); err != nil {
		t.Errorf("an address let by: %v", err)
	}
	if err := Held("api.openai.com:443"); err != no {
		t.Errorf("a refused address: %v", err)
	}
	inner := Hold(nil)
	if err := Held("api.openai.com:443"); err != nil {
		t.Errorf("held by nothing: %v", err)
	}
	inner()
	if err := Held("api.openai.com:443"); err != no {
		t.Errorf("not put back: %v", err)
	}
	undo()
	if err := Held("api.openai.com:443"); err != nil {
		t.Errorf("still held: %v", err)
	}
}

// refused holds everything back for the test, and tells what was asked for.
func refused(t *testing.T) (asked func() []string, no error) {
	t.Helper()
	var got []string
	no = errors.New("held here")
	t.Cleanup(Hold(func(addr string) error { got = append(got, addr); return no }))
	return func() []string { was := got; got = nil; return was }, no
}

func TestDialHeld(t *testing.T) {
	withNoHold(t)
	dialled := 0
	dial := Dial(func(context.Context, string, string) (net.Conn, error) { dialled++; return nil, nil })
	if _, err := dial(context.Background(), "tcp", "vendor.invalid:443"); err != nil || dialled != 1 {
		t.Fatalf("held by nothing: %v, dialled %d times", err, dialled)
	}
	asked, no := refused(t)
	for name, dial := range map[string]func(context.Context, string, string) (net.Conn, error){"a dial of its own": dial, "the plain one": Dial(nil)} {
		if _, err := dial(context.Background(), "tcp", "vendor.invalid:443"); !errors.Is(err, no) || dialled != 1 {
			t.Errorf("%s: %v, dialled %d times", name, err, dialled)
		}
		if got := asked(); !slices.Equal(got, []string{"vendor.invalid:443"}) {
			t.Errorf("%s asked about %q", name, got)
		}
	}
}

func TestLookupHeld(t *testing.T) {
	asked, no := refused(t)
	if _, err := LookupIPAddr(context.Background(), "vendor.invalid"); !errors.Is(err, no) {
		t.Errorf("a name: %v", err)
	}
	if got := asked(); !slices.Equal(got, []string{"vendor.invalid"}) {
		t.Errorf("asked about %q", got)
	}
	// an address is its own answer: nobody is asked
	for _, a := range []string{"203.0.113.9", "2001:db8::9"} {
		if ips, err := LookupIPAddr(context.Background(), a); err != nil || len(ips) != 1 || ips[0].String() != a || len(asked()) != 0 {
			t.Errorf("%s: %v, %v", a, ips, err)
		}
	}
}

// A packet's address is asked about once a packet: spelled out, it would
// be an allocation each.
func TestHeldAddrPort(t *testing.T) {
	withNoHold(t)
	at := netip.MustParseAddrPort("203.0.113.9:3478")
	if n := AllocsPerRun(100, func() {
		if HeldAddrPort(at) != nil {
			t.Error("held by nothing")
		}
	}); n != 0 {
		t.Errorf("%v allocations a packet", n)
	}
	asked, no := refused(t)
	if err := HeldAddrPort(at); err != no {
		t.Errorf("a refused address: %v", err)
	}
	if got := asked(); !slices.Equal(got, []string{at.String()}) {
		t.Errorf("asked about %q", got)
	}
}
