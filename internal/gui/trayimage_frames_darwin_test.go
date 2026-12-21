//go:build darwin && cgo && !nogui

package gui

import (
	"os"
	"testing"
)

// While requests are in flight the bird's beat sets a frame up to 16 times
// a second. Each frame is read into an image once and that image is used
// again, beside the cells and as the menu bar's icon alike: a new image a
// frame was decoded from its PNG again at every draw. A frame is known by
// its bytes, so a copy of them (as the click's flap reads them, afresh each
// time) is the same image, and two frames are never one.
func TestTrayBirdFramesReadOnce(t *testing.T) {
	still, err := os.ReadFile("tray.png")
	if err != nil {
		t.Fatal(err)
	}
	// the loop's first frame is the still bird's bytes, so not listed twice
	frames := append([][]byte{trayActiveBird}, trayLoopBirds...)
	if len(trayLoopBirds) < 2 {
		t.Fatalf("%d loop frames", len(trayLoopBirds))
	}
	for _, icon := range []bool{false, true} {
		var held []func()
		first := map[uintptr]int{}
		ids := make([]uintptr, len(frames))
		for round := 0; round < 3; round++ {
			for i, f := range frames {
				id, letGo := trayBirdHeld(append([]byte(nil), f...), icon, 22)
				held = append(held, letGo)
				if id == 0 {
					t.Fatalf("icon %v: frame %d read as nothing", icon, i)
				}
				if round == 0 {
					if j, ok := first[id]; ok {
						t.Errorf("icon %v: frames %d and %d read as one image", icon, j, i)
					}
					first[id], ids[i] = i, id
				} else if id != ids[i] {
					t.Errorf("icon %v: frame %d read again as another image (round %d)", icon, i, round)
				}
			}
		}
		for _, f := range held {
			f()
		}
	}
	// the still bird and the loop's first frame are the same bytes: one image
	s, letS := trayBirdHeld(still, false, 22)
	l, letL := trayBirdHeld(trayLoopBirds[0], false, 22)
	letS()
	letL()
	if s != l {
		t.Error("the still bird and the loop's first frame were read twice")
	}
	// a bar of another height is another icon, the cells' image unchanged
	a, letA := trayBirdHeld(still, true, 22)
	b, letB := trayBirdHeld(still, true, 24)
	c, letC := trayBirdHeld(still, false, 24)
	d, letD := trayBirdHeld(still, false, 22)
	defer letA()
	defer letB()
	defer letC()
	defer letD()
	if a == b {
		t.Error("the icon kept its size when the bar's height changed")
	}
	if c != d {
		t.Error("the cells' bird was read again for another bar height")
	}
}
