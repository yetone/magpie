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
