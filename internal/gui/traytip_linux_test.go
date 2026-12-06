//go:build linux && !nogui

package gui

import (
	"image"
	"image/color"
	"testing"
)

// A StatusNotifierItem pixmap is ARGB32 in network byte order, its colour
// not premultiplied for the hosts that read it so: Wails' own premultiplied
// it, so a half-covered white pixel went out as half-grey and the bird's
// soft edges were dimmed on a dark bar.
func TestTrayPixmapStraightARGB(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.SetNRGBA(0, 0, color.NRGBA{0xff, 0xff, 0xff, 0x80})
	img.SetNRGBA(1, 0, color.NRGBA{0x1f, 0x2f, 0x3f, 0xff})
	px := trayPixmap(img, false)
	if px.W != 2 || px.H != 1 {
		t.Fatalf("pixmap %dx%d, want 2x1", px.W, px.H)
	}
	want := []byte{0x80, 0xff, 0xff, 0xff, 0xff, 0x1f, 0x2f, 0x3f}
	if string(px.Pix) != string(want) {
		t.Fatalf("pixmap % x, want % x", px.Pix, want)
	}
	// premultiplied, for swaybar: the colour scaled by its alpha
	px = trayPixmap(img, true)
	want = []byte{0x80, 0x80, 0x80, 0x80, 0xff, 0x1f, 0x2f, 0x3f}
	if string(px.Pix) != string(want) {
		t.Fatalf("premultiplied pixmap % x, want % x", px.Pix, want)
	}
	birds := linuxTrayBirds(trayGlyphLight)
	if len(birds) == 0 {
		t.Fatal("no Linux tray birds")
	}
	for _, b := range birds {
		p := trayPixmap(b, false)
		if len(p.Pix) != p.W*p.H*4 {
			t.Errorf("%dpx: %d bytes, want %d", p.W, len(p.Pix), p.W*p.H*4)
		}
	}
}

// swaybar hands an item's pixmap to cairo as CAIRO_FORMAT_ARGB32, which is
// premultiplied, and draws it OVER the bar. A pixel with alpha 0 that kept
// the bird's white added white to the bar, and every size of the bird was
// a white square (thanh_thi56364 on X). Every pixmap the Linux tray sends,
// in both colours and both readings, has no colour where it has no alpha,
// and a premultiplied one no channel past its alpha.
func TestTrayPixmapClearIsBlack(t *testing.T) {
	for _, light := range []bool{false, true} {
		for _, premul := range []bool{false, true} {
			birds := linuxTrayBirds(linuxTrayColour(light))
			if len(birds) == 0 {
				t.Fatal("no Linux tray birds")
			}
			for _, b := range birds {
				p := trayPixmap(b, premul)
				clear := 0
				for i := 0; i+3 < len(p.Pix); i += 4 {
					a, r, g, bl := p.Pix[i], p.Pix[i+1], p.Pix[i+2], p.Pix[i+3]
					if a == 0 {
						clear++
						if r|g|bl != 0 {
							t.Fatalf("light=%v premul=%v %dpx: pixel %d has alpha 0 and colour %02x%02x%02x",
								light, premul, p.W, i/4, r, g, bl)
						}
					}
					if premul && (r > a || g > a || bl > a) {
						t.Fatalf("light=%v %dpx: premultiplied pixel %d has %02x%02x%02x over alpha %02x",
							light, p.W, i/4, r, g, bl, a)
					}
				}
				if clear == 0 {
					t.Fatalf("%dpx: no clear pixel, the bird has no background", p.W)
				}
			}
		}
	}
}

// Only a bus where every tray host reads pixmaps premultiplied gets them
// so: one IconPixmap is read by all of them, and none (or one that can't
// be told) leaves them straight, as the spec's own host (KDE) reads them.
func TestTrayHostsPremultiply(t *testing.T) {
	for _, c := range []struct {
		comms []string
		want  bool
	}{
		{nil, false},
		{[]string{"swaybar"}, true},
		{[]string{"swaybar", "swaybar"}, true}, // its org.kde and org.freedesktop names
		{[]string{"waybar"}, false},
		{[]string{"swaybar", "waybar"}, false},
		{[]string{"swaybar", ""}, false},
		{[]string{"gnome-shell"}, false},
		{[]string{"plasmashell"}, false},
	} {
		if got := hostsPremultiply(c.comms); got != c.want {
			t.Errorf("hostsPremultiply(%q) = %v, want %v", c.comms, got, c.want)
		}
	}
	for n, want := range map[string]bool{
		"org.kde.StatusNotifierHost-4242":         true,
		"org.freedesktop.StatusNotifierHost-4242": true,
		"org.kde.StatusNotifierWatcher":           false,
		"org.kde.StatusNotifierItem-4242-1":       false,
		":1.42":                                   false,
	} {
		if got := trayHostName(n); got != want {
			t.Errorf("trayHostName(%q) = %v, want %v", n, got, want)
		}
	}
}
