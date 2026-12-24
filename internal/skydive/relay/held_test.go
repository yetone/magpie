package relay

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
)

// A way out asks netguard.Hold before it is dialled, over TCP and UDP.
func TestDialHeld(t *testing.T) {
	no := errors.New("held here")
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return no }))
	r := &Relay{ctx: context.Background()}
	for _, to := range []far{{tcp: true, addr: "198.18.0.9:443"}, {addr: "198.18.0.9:3478"}} {
		if _, err := r.dial(to); !errors.Is(err, no) {
			t.Errorf("%s: %v", to, err)
		}
	}
	if !slices.Equal(asked, []string{"198.18.0.9:443", "198.18.0.9:3478"}) {
		t.Errorf("asked about %q", asked)
	}
}
