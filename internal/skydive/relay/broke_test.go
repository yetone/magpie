package relay

import (
	"sync/atomic"
	"testing"
	"time"
)

// What a relay's goroutine panics on ends that relay, and not magpie.
func TestARelayThatPanicsEndsAlone(t *testing.T) {
	quick(t, time.Minute)
	ended := make(chan Stats, 1)
	var broken atomic.Bool
	o := options()
	o.Live = func() bool {
		if broken.Load() {
			panic("on purpose")
		}
		return true
	}
	o.Ended = func(s Stats) { ended <- s }
	sdp, r := open(t, line("udp", udpFar(t), 9, ""), o)
	dial(t, doorsOf(t, sdp)[0]).hears(t, "hello")
	broken.Store(true)
	select {
	case s := <-ended:
		if s.Why != "it broke" {
			t.Errorf("ended: %+v", s)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("never ended")
	}
	r.Close()
}
