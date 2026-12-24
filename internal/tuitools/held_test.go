package tuitools

import (
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
)

// The callback is dialled by hand, so it asks netguard.Hold itself.
func TestPostHeld(t *testing.T) {
	no := errors.New("held here")
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return no }))
	if _, _, err := post("http://callback.invalid/tools", nil); !errors.Is(err, no) {
		t.Errorf("got %v", err)
	}
	if !slices.Equal(asked, []string{"callback.invalid:80"}) {
		t.Errorf("asked about %q", asked)
	}
}
