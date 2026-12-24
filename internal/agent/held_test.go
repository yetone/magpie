package agent

import (
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/netguard"
)

// The probes of magpie's own addresses dial by themselves, so each asks
// netguard.Hold, of the proxy where there is one.
func TestProbesHeld(t *testing.T) {
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return errors.New("held here") }))
	for name, c := range map[string]struct {
		addr  string
		probe func() bool
	}{
		"an address of the gateway's":       {"gateway.invalid:3425", func() bool { return realReachProbe("http://gateway.invalid:3425") }},
		"it through a proxy":                {"proxy.invalid:8080", func() bool { return realProxyProbe("http://gateway.invalid:3425/v1", "http://proxy.invalid:8080") }},
		"Windows' address on a WSL network": {net.JoinHostPort("198.18.0.9", gateway.Port()), func() bool { return wslViaListening("198.18.0.9") }},
	} {
		asked = nil
		began := time.Now()
		if c.probe() {
			t.Errorf("%s: answered", name)
		}
		if !slices.Equal(asked, []string{c.addr}) {
			t.Errorf("%s: asked about %q, want %s", name, asked, c.addr)
		}
		// wslViaListening waits 15s for a gateway that is about to listen
		if d := time.Since(began); d > 10*time.Second {
			t.Errorf("%s: waited %v for an address that is held", name, d)
		}
	}
}
