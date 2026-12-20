//go:build !nogui

package gui

import (
	"bytes"
	"image/png"
	"testing"
)

// The held pose is a drawn frame of the bird's size, not the still bird,
// and the bird at rest (a flap's end, the menu bar's cards) is it while
// requests are in flight.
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
}
