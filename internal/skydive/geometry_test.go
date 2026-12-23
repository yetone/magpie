package skydive

import (
	"math"
	"testing"
)

func TestFrameFor(t *testing.T) {
	for _, d := range []Rect{{0, 0, 1920, 1080}, {0, 0, 1512, 982}, {-1080, 0, 1080, 1920}, {0, 0, 3840, 1080}, {0, 0, 800, 600}} {
		f := FrameFor(d)
		if f.W%16 != 0 || f.H%16 != 0 || f.W > maxSide || f.H > maxSide || f.W < 16 || f.H < 16 {
			t.Errorf("%v is sent as %dx%d", d, f.W, f.H)
		}
		if off := math.Abs(float64(f.W)/float64(f.H)/(d.W/d.H) - 1); off > .03 {
			t.Errorf("%v as %dx%d is out of shape by %.3f", d, f.W, f.H, off)
		}
	}
}

func TestDesktopPoints(t *testing.T) {
	f := FrameFor(Rect{-1920, 100, 1920, 1080}) // left of the main display
	for _, p := range [][2]float64{{0, 0}, {640, 360}, {float64(f.W), float64(f.H)}, {1, 700}} {
		x, y, ok := f.ToDesktop(p[0], p[1])
		if !ok || !f.Display.Contains(x, y) {
			t.Errorf("%v is %v,%v, off the display", p, x, y)
		}
		bx, by := f.ToPicture(x, y)
		if math.Abs(bx-p[0]) > 1 || math.Abs(by-p[1]) > 1 {
			t.Errorf("%v comes back as %v,%v", p, bx, by)
		}
	}
	for _, p := range [][2]float64{{-1, 5}, {5, -1}, {float64(f.W) + 1, 5}, {math.NaN(), 5}} {
		if _, _, ok := f.ToDesktop(p[0], p[1]); ok {
			t.Errorf("%v is outside the picture and was taken", p)
		}
	}
	if x, y := f.Clamp(5000, -5000); !f.Display.Contains(x, y) {
		t.Errorf("clamped to %v,%v", x, y)
	}
}
