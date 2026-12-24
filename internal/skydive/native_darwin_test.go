//go:build darwin && cgo && !nogui

package skydive

import "testing"

// The picture as it is encoded (YCbCr) and as a still is made of (BGRA): the
// screen at the left, each display small in the strip, the one shown as it
// is now with a red line around it, and one there is no picture of yet grey.
func TestStripDrawn(t *testing.T) {
	const green, blue, red, black, grey = "green", "blue", "red", "black", "grey"
	colour := func(p []byte) string {
		near := func(b, g, r int) bool {
			for i, want := range []int{b, g, r} {
				if d := int(p[i]) - want; d > 40 || d < -40 {
					return false
				}
			}
			return true
		}
		switch {
		case near(0, 255, 0):
			return green
		case near(255, 0, 0):
			return blue
		case near(48, 59, 255):
			return red
		case near(0, 0, 0) && p[0] < 24:
			return black
		case near(56, 56, 56):
			return grey
		}
		return "neither"
	}
	for _, on := range []uint32{1, 2, 3} {
		s, _ := shotOf([]Display{builtIn, beside, left}, 0, on)
		for kind, bgra := range map[string]bool{"video": false, "still": true} {
			f := s.frame
			small := s.thumbs(f)
			b := stripTried(f, small, bgra)
			if b == nil {
				t.Fatalf("%s: no picture", kind)
			}
			is := func(what string, x, y int, want string) {
				t.Helper()
				if got := colour(b[4*(y*f.W+x):]); got != want {
					t.Errorf("%s with %d shown: %s, at %d,%d, is %s %v, not %s", kind, on, what, x, y, got, b[4*(y*f.W+x):][:3], want)
				}
			}
			for _, y := range []int{2, f.H / 2, f.H - 3} {
				is("the screen", 2, y, green)
				is("its right edge", f.wide()-3, y, green)
				is("the strip's left edge", f.wide()+2, y, black)
				is("the strip's right edge", f.W-3, y, black)
			}
			is("below them all", f.W-f.Side/2, f.H-3, black)
			for i, b := range small {
				want, line := blue, black
				switch {
				case b.On:
					want, line = green, red
				case i == len(small)-1:
					want = grey
				}
				for _, x := range []int{b.X + 4, b.X + b.W/2, b.X + b.W - 5} {
					for _, y := range []int{b.Y + 4, b.Y + b.H/2, b.Y + b.H - 5} {
						is("a small picture", x, y, want)
					}
				}
				is("the line at its left", b.X-2, b.Y+b.H/2, line)
				is("the line at its right", b.X+b.W, b.Y+b.H/2, line)
				is("the line over it", b.X+b.W/2, b.Y-2, line)
				is("the line under it", b.X+b.W/2, b.Y+b.H, line)
				is("past the line", b.X-3, b.Y+b.H/2, black)
			}
		}
	}
}

func BenchmarkStrip(b *testing.B) {
	s, _ := shotOf([]Display{builtIn, beside}, 0, 1)
	for b.Loop() {
		stripTried(s.frame, s.thumbs(s.frame), false)
	}
}
