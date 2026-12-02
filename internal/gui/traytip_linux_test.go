//go:build linux && !nogui

package gui

import (
	"image"
	"image/color"
	"testing"
)

// A StatusNotifierItem pixmap is ARGB32 in network byte order, its colour
// not premultiplied: Wails' own premultiplied it, so a half-covered white
// pixel went out as half-grey and the bird's soft edges were dimmed on a
// dark bar.
func TestTrayPixmapStraightARGB(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{0xff, 0xff, 0xff, 0x80})
	img.SetNRGBA(1, 0, color.NRGBA{0x1f, 0x2f, 0x3f, 0xff})
	px := trayPixmap(img)
	if px.W != 2 || px.H != 1 {
		t.Fatalf("pixmap %dx%d, want 2x1", px.W, px.H)
	}
	want := []byte{0x80, 0xff, 0xff, 0xff, 0xff, 0x1f, 0x2f, 0x3f}
	if string(px.Pix) != string(want) {
		t.Fatalf("pixmap % x, want % x", px.Pix, want)
	}
	birds := linuxTrayBirds(trayGlyphLight)
	if len(birds) == 0 {
		t.Fatal("no Linux tray birds")
	}
	for _, b := range birds {
		p := trayPixmap(b)
		if len(p.Pix) != p.W*p.H*4 {
			t.Errorf("%dpx: %d bytes, want %d", p.W, len(p.Pix), p.W*p.H*4)
		}
	}
}
