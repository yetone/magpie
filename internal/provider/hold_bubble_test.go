package provider

import (
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// heldFlight is the whole process's, and a test that reads the catalog
// inside a synctest bubble builds in it while a request outside the
// bubble (in #8086 a gateway's) can miss the same key. Waiting on
// a channel the bubble's build made was a fatal error, "select on
// synctest channel from outside bubble", which took internal/gui's
// tests down in TestGatewayModeStatsNameTheGatewaySessions (#8086). The
// caller outside now waits on the build and takes what it built.
func TestHeldBuildInABubbleWaitedOutside(t *testing.T) {
	release := Hold()
	defer release()
	dropHeld()
	started, ahead := make(chan struct{}), make(chan struct{})
	second := make(chan int, 1)
	var n atomic.Int64
	go func() {
		<-started
		go func() { second <- heldOf("t-bubble", func() int { n.Add(1); return 2 }) }()
		// the build goes on until the caller outside waits on it
		for deadline := time.Now().Add(10 * time.Second); !waiting() && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		close(ahead)
	}()
	synctest.Test(t, func(t *testing.T) {
		if v := heldOf("t-bubble", func() int { close(started); <-ahead; return 1 }); v != 1 {
			t.Errorf("the bubble's build gave %d", v)
		}
	})
	select {
	case v := <-second:
		if v != 1 || n.Load() != 0 {
			t.Fatalf("the caller outside got %d and built %d times; want the bubble's 1, built by it", v, n.Load())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the caller outside never had its answer")
	}
}

// The other way round: a caller in a bubble that misses while a build
// outside it is under way waits for that build, with the bubble's clock
// where it was (TestGatewayModeStatsNameTheGatewaySessions checks it
// doesn't move during a query), and takes what it built.
func TestHeldBuildOutsideWaitedInABubble(t *testing.T) {
	release := Hold()
	defer release()
	dropHeld()
	goAhead, first := heldBuilding(t, "t-outside", 1)
	defer goAhead()
	go func() {
		for deadline := time.Now().Add(10 * time.Second); !waiting() && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		goAhead()
	}()
	synctest.Test(t, func(t *testing.T) {
		at := time.Now()
		var n atomic.Int64
		if v := heldOf("t-outside", func() int { n.Add(1); return 2 }); v != 1 || n.Load() != 0 {
			t.Errorf("the caller in the bubble got %d and built %d times; want the build outside's 1", v, n.Load())
		}
		if now := time.Now(); !now.Equal(at) {
			t.Errorf("the bubble's clock moved from %v to %v while it waited", at, now)
		}
	})
	select {
	case v := <-first:
		if v != 1 {
			t.Fatalf("the builder got %d", v)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the build outside the bubble never ended")
	}
}

// A caller that gives up on a build at heldWait leaves nothing waiting
// behind it. A build that never ends would otherwise keep a goroutine for
// each caller that came while it was stuck, every request's.
func TestHeldWaitersGivingUpLeaveNothing(t *testing.T) {
	old := heldWait
	heldWait = time.Millisecond
	defer func() { heldWait = old }()
	release := Hold()
	defer release()
	dropHeld()
	goAhead, _ := heldBuilding(t, "t-leave", 0)
	defer goAhead()
	before := runtime.NumGoroutine()
	for range 50 {
		heldOf("t-leave", func() int { return 1 })
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		n := runtime.NumGoroutine()
		if n <= before+5 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines more than before 50 callers gave up on a stuck build", n-before)
		}
	}
}
