package gateway

import (
	"testing"
	"time"
)

// wallSlack: how far above its rung a rest may read. A rest's end is on
// the wall clock alone (onWall), so time.Until reads the wall clock too,
// and a clock stepped back between the rest and the reading (time sync on
// a VM, WSL under load) reads a little more than the rung (#8371).
const wallSlack = 2 * time.Second

// restNear: d is want, less up to below for the time the test took, or
// up to wallSlack more.
func restNear(d, want, below time.Duration) bool {
	return d > want-below && d <= want+wallSlack
}

// A rest read a second after the wall clock went back a second still
// matches its rung; one a rung off does not.
func TestRestNearTakesAWallStep(t *testing.T) {
	until := onWall(time.Now().Add(30 * time.Minute))
	if !restNear(until.Sub(time.Now().Add(-time.Second)), 30*time.Minute, time.Minute) {
		t.Error("a rest read after a one-second step back fails its rung")
	}
	if restNear(2*time.Hour, 30*time.Minute, time.Minute) || restNear(29*time.Minute, 30*time.Minute, time.Second) {
		t.Error("another rung matched")
	}
}
