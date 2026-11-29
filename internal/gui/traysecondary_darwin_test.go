//go:build !nogui

package gui

import "testing"

// A left click on the tray icon on macOS 27 reaches the app as no event,
// so Wails reads a right click's old mouse-down as this click's and opens
// the menu: such a click is a left one here, and opens the panel.
func TestTrayStaleRightClickIsLeft(t *testing.T) {
	const left, rightDown, moved, kit = 1, 3, 5, 13
	for _, c := range []struct {
		name              string
		typ               int
		eventAge, seenAge float64
		pressed           uint64
		want              bool
	}{
		{"fresh right click", rightDown, 0.01, 0.01, 0, true},
		{"right click dequeued late", rightDown, 3, 0.01, 0, true},
		{"right click no monitor saw", rightDown, 0.02, -1, 0, true},
		{"right button held", kit, 40, 40, 2, true},
		{"stale right mouse-down", rightDown, 90, 90, 0, false},
		{"stale right, never seen", rightDown, 90, -1, 0, false},
		{"stale right, left held", rightDown, 90, 90, 1, false},
		{"just over a second", rightDown, 1.2, 1.2, 0, false},
		{"left mouse-down", left, 0, -1, 1, false},
		{"system event", kit, 0, -1, 0, false},
		{"mouse moved", moved, 0, -1, 0, false},
		{"no event", 0, -1, -1, 0, false},
	} {
		if got := secondaryClick(c.typ, c.eventAge, c.seenAge, c.pressed); got != c.want {
			t.Errorf("%s: secondary = %v, want %v", c.name, got, c.want)
		}
	}
}
