package wslrun

import (
	"net"
	"testing"
	"time"
)

// The WSL networks are listed once a second at most, however often the
// gateway asks, and a network WSL's VM brings up is seen after it.
func TestNetsReadOncePerSecond(t *testing.T) {
	oldRead, oldClock := readNets, netsClock
	now, reads := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), 0
	_, nat, _ := net.ParseCIDR("172.28.80.1/20")
	list := []*net.IPNet{}
	readNets = func() []*net.IPNet { reads++; return list }
	netsClock = func() time.Time { return now }
	reset := func() {
		netsRead.Lock()
		netsRead.at, netsRead.out = time.Time{}, nil
		netsRead.Unlock()
	}
	reset()
	t.Cleanup(func() { readNets, netsClock = oldRead, oldClock; reset() })
	for range 1000 {
		if len(freshNets()) != 0 {
			t.Fatal("a network from nowhere")
		}
	}
	if reads != 1 {
		t.Fatalf("%d reads for 1000 asks in one instant", reads)
	}
	list = append(list, nat)
	now = now.Add(netsFresh - time.Millisecond)
	if len(freshNets()) != 0 || reads != 1 {
		t.Fatalf("read again inside the second (%d reads)", reads)
	}
	now = now.Add(time.Millisecond)
	if got := freshNets(); len(got) != 1 || got[0] != nat || reads != 2 {
		t.Fatalf("WSL's network not seen after the second: %v (%d reads)", got, reads)
	}
	now = now.Add(-time.Hour)
	if freshNets(); reads != 3 {
		t.Fatalf("a clock set back kept the read (%d reads)", reads)
	}
	if got := freshNets(); cap(got) != len(got) {
		t.Fatal("an append to the shared list could write into it")
	}
}

func BenchmarkNets(b *testing.B) {
	b.Run("cached", func(b *testing.B) {
		for b.Loop() {
			freshNets()
		}
	})
	b.Run("uncached", func(b *testing.B) {
		for b.Loop() {
			nets()
		}
	})
}
