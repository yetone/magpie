package otlp

import (
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/netguard"
)

// The exporter's connection to a collector asks netguard.Hold first.
func TestOTelHeld(t *testing.T) {
	e := newOTelExporter()
	t.Cleanup(e.cancel)
	no := errors.New("held here")
	var asked []string
	t.Cleanup(netguard.Hold(func(addr string) error { asked = append(asked, addr); return no }))
	if resp, err := e.client.Get("http://collector.invalid:4318/v1/traces"); !errors.Is(err, no) {
		if err == nil {
			resp.Body.Close()
		}
		t.Errorf("got %v", err)
	}
	if !slices.Equal(asked, []string{"collector.invalid:4318"}) {
		t.Errorf("asked about %q", asked)
	}
}
