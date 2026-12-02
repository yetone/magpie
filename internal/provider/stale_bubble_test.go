package provider

import (
	"testing"
	"testing/synctest"
	"time"
)

// A sweep armed inside a test's synctest bubble is on the bubble's clock
// (from 2000-01-01) and never runs once the bubble ends. Its next, always
// before now outside, kept every later arm from arming, so nothing held
// after it was swept again in that test process. Only tests make bubbles.
func TestStaleSweepArmedAfterABubble(t *testing.T) {
	old := heldFor
	heldFor = 20 * time.Millisecond
	defer func() { heldFor = old }()
	synctest.Test(t, func(t *testing.T) {
		release := Hold()
		heldOf("t-sweep-in-bubble", func() int { return 1 })
		release()
	})
	release := Hold()
	heldOf("t-sweep", func() int { return 1 })
	release()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		held.Lock()
		_, still := held.built["t-sweep"]
		held.Unlock()
		if !still {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("held for 20ms after a bubble armed the sweep, and still held 10s later: no sweep was armed")
		}
	}
}
