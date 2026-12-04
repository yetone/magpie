package gui

import (
	"testing"
	"time"
)

// A window is drawn again when it comes back to the front only after
// sitting behind others for the whole of long, counted from the first
// time it went behind; shown, hidden or minimised in between, it is drawn
// by its showing, and the time behind starts again.
func TestFrontWatchCountsTimeBehind(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	const long = time.Minute
	var f frontWatch
	if f.back(1, t0, long) {
		t.Error("a window never behind another was drawn again")
	}
	f.left(1, t0)
	if f.back(1, t0.Add(long-time.Second), long) {
		t.Error("drawn again after less than long behind")
	}
	f.left(1, t0)
	f.left(1, t0.Add(long/2)) // a second deactivation doesn't restart it
	if !f.back(1, t0.Add(long), long) {
		t.Error("not drawn again after long behind")
	}
	if f.back(1, t0.Add(2*long), long) {
		t.Error("drawn again twice for one time behind")
	}
	f.left(1, t0)
	f.drawn(1) // minimised, hidden or shown: its showing draws it
	if f.back(1, t0.Add(time.Hour), long) {
		t.Error("drawn again after its showing drew it")
	}
	f.left(1, t0)
	f.left(2, t0.Add(long))
	if f.back(2, t0.Add(long+time.Second), long) {
		t.Error("another window's time behind was counted")
	}
	if !f.back(1, t0.Add(long+time.Second), long) {
		t.Error("window 1 lost its time behind to window 2's")
	}
}

// A window shown counts its time behind from then until it is activated:
// one an update restart shows behind the app in front is never
// deactivated (tuke on 0.1.5584). Minimised, it counts from then too, and
// only a restore after a minimise is one.
func TestFrontWatchCountsFromShownAndMinimised(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 15, 7, 27, 0, time.UTC)
	const long = time.Minute
	var f frontWatch
	f.shown(1, t0)
	if !f.back(1, t0.Add(8*time.Minute), long) {
		t.Error("a window shown behind wasn't drawn again when clicked 8 minutes later")
	}
	f.left(1, t0)
	f.shown(1, t0.Add(time.Hour)) // shown again: drawn by its showing
	if f.back(1, t0.Add(time.Hour+time.Second), long) {
		t.Error("a window shown and activated at once was drawn again")
	}
	if f.restored(2) {
		t.Error("a window never minimised was restored")
	}
	f.minimised(2, t0)
	if !f.restored(2) || f.restored(2) {
		t.Error("a minimise isn't restored exactly once")
	}
	if !f.back(2, t0.Add(long), long) {
		t.Error("a window minimised for long wasn't drawn again")
	}
	f.minimised(3, t0)
	f.drawn(3)
	if f.restored(3) {
		t.Error("a window hidden while minimised was restored")
	}
}
