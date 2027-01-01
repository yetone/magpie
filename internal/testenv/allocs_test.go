package testenv

import (
	"sync/atomic"
	"testing"
	"time"
)

// TestAllocsPerRunWaitsForTheWarmUps: a count starts once the stand-ins'
// first runs are over, so what they allocate isn't in it (#12121).
func TestAllocsPerRunWaitsForTheWarmUps(t *testing.T) {
	var over, early atomic.Bool
	release := make(chan struct{})
	warming.Add(1)
	go func() {
		<-release
		over.Store(true)
		warming.Done()
	}()
	time.AfterFunc(20*time.Millisecond, func() { close(release) })
	AllocsPerRun(1, func() {
		if !over.Load() {
			early.Store(true)
		}
	})
	if early.Load() {
		t.Error("counted while a first run was still under way")
	}
}
