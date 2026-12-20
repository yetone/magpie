//go:build !nogui

package gui

import (
	"bytes"
	"image/png"
	"testing"
)

// The held pose (Reduce Motion) is a drawn frame of the bird's size, not
// the still bird, and the bird at rest (a flap's end, the menu bar's
// cards) is it while held, or the beat's frame while it beats.
func TestTrayBusyHeldPose(t *testing.T) {
	if len(trayActiveBird) == 0 || bytes.Equal(trayActiveBird, trayIcon) {
		t.Fatal("no held pose apart from the still bird")
	}
	held, err := png.DecodeConfig(bytes.NewReader(trayActiveBird))
	if err != nil {
		t.Fatal(err)
	}
	still, _ := png.DecodeConfig(bytes.NewReader(trayIcon))
	if held.Width != still.Width || held.Height != still.Height {
		t.Fatalf("held pose %dx%d, the still bird %dx%d", held.Width, held.Height, still.Width, still.Height)
	}
	h := &host{}
	if !bytes.Equal(h.restFrame(), trayIcon) {
		t.Fatal("idle, the bird at rest isn't the still bird")
	}
	h.birdActive.Store(true)
	if !bytes.Equal(h.restFrame(), trayActiveBird) {
		t.Fatal("with requests in flight, the bird at rest isn't the held pose")
	}
	h.birdActive.Store(false)
	h.birdBeat.Store(&trayLoopBirds[3])
	if !bytes.Equal(h.restFrame(), trayLoopBirds[3]) {
		t.Fatal("while it beats, the bird at rest isn't the beat's frame")
	}
}

// The beat is trayloop's 12 frames, as many as the state machine plays,
// each a template image of the bird's size (black, the menu bar colours
// it), and they move: no two frames in a row alike, the last and the
// first included.
func TestTrayLoopFrames(t *testing.T) {
	if len(trayLoopBirds) != newBusyState().frames {
		t.Fatalf("%d loop frames, the beat plays %d", len(trayLoopBirds), newBusyState().frames)
	}
	still, _ := png.DecodeConfig(bytes.NewReader(trayIcon))
	for i, b := range trayLoopBirds {
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if r := im.Bounds(); r.Dx() != still.Width || r.Dy() != still.Height {
			t.Fatalf("frame %d is %v, the still bird %dx%d", i, r, still.Width, still.Height)
		}
		for y := 0; y < still.Height; y++ {
			for x := 0; x < still.Width; x++ {
				if r, g, bl, a := im.At(x, y).RGBA(); a > 0 && (r|g|bl) != 0 {
					t.Fatalf("frame %d has colour at %d,%d: a template image is black", i, x, y)
				}
			}
		}
		if next := trayLoopBirds[(i+1)%len(trayLoopBirds)]; bytes.Equal(b, next) {
			t.Fatalf("frames %d and %d are alike", i, (i+1)%len(trayLoopBirds))
		}
	}
}
