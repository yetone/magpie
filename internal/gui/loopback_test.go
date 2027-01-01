package gui

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestLoopbackHosts(t *testing.T) {
	for h, want := range map[string]bool{
		"localhost": true, "localhost:11434": true, "ollama.localhost": true,
		"127.0.0.1": true, "127.0.0.1:3425": true, "127.1.2.3": true,
		"[::1]:8080": true, "::1": true, "[::1]": true,
		"relay.example": false, "relay.example:443": false, "new-api": false,
		"10.0.0.1": false, "10.0.0.1:80": false, "[2001:db8::1]:443": false,
		"1.2.3": false, "": false, "cafe": false, "localhost.example": false,
	} {
		if got := loopback(h); got != want {
			t.Errorf("loopback(%q) = %v, want %v", h, got, want)
		}
	}
}

// A provider's host by name, checked for each of its addresses on every
// Providers refresh, costs no allocation: SplitHostPort's and ParseIP's
// errors for a name without a port were seven.
func TestLoopbackNameAllocatesNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocation counts differ under -race")
	}
	for _, h := range []string{"relay.example.com", "new-api", "api.example.com:443"} {
		if n := testenv.AllocsPerRun(100, func() { loopback(h) }); n != 0 {
			t.Errorf("loopback(%q) made %v allocations", h, n)
		}
	}
}
