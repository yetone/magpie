package ppocr

import (
	"image"
	"math"
	"testing"
)

// A line is read off the image where it lies as it is off a copy of the
// image turned for it to run left to right.
func TestLineReadWhereItLies(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 90, 70))
	for i := range m.Pix {
		m.Pix[i] = uint8(i * 7 % 251)
	}
	size := m.Rect.Size()
	for way := range Turn(4) {
		shift := way.Shift(size)
		seen := image.NewRGBA(way.Up(m.Rect).Add(shift))
		if seen.Rect.Min != (image.Point{}) {
			t.Fatalf("turn %d: the image is seen at %v", way, seen.Rect)
		}
		for y := range size.Y {
			for x := range size.X {
				at := image.Rect(x, y, x+1, y+1)
				if back := way.Down(way.Up(at)); back != at {
					t.Fatalf("turn %d: %v is back at %v", way, at, back)
				}
				p := way.Up(at).Min.Add(shift)
				seen.SetRGBA(p.X, p.Y, m.RGBAAt(x, y))
			}
		}
		box := image.Rect(12, 15, 62, 35) // in seen
		const rw, stride = 120, 128
		got, want := make([]float32, 3*recH*stride), make([]float32, 3*recH*stride)
		half := [3]float32{0.5, 0.5, 0.5}
		lineIn(m, box.Sub(shift), way, rw, stride, got)
		resample(seen, box, rw, recH, stride, want, half, half)
		for i := range got {
			if math.Abs(float64(got[i]-want[i])) > 1e-4 {
				t.Fatalf("turn %d: %v at %d, not %v", way, got[i], i, want[i])
			}
		}
	}
}

// Which other ways a line is read is told by its box and how sure the model
// was: no upright text costs more than it did.
func TestWaysALineMayRun(t *testing.T) {
	sure, unsure := reading{n: 10, sum: 9.7}, reading{n: 10, sum: 6}
	for _, c := range []struct {
		name string
		l    reading
		w, h int
		want int
	}{
		{"a line", sure, 300, 30, 0},
		{"one upside down", unsure, 300, 30, 1},
		{"one with nothing read", reading{}, 300, 30, 1},
		{"one on its side", unsure, 30, 300, 2},
		{"one on its side, thought sure", sure, 30, 300, 2},
		{"a tall character", reading{n: 1, sum: 0.98}, 16, 30, 0},
		{"a character", unsure, 30, 30, 0},
	} {
		if got := len(c.l.ways(image.Rect(5, 5, 5+c.w, 5+c.h))); got != c.want {
			t.Errorf("%s is read %d other ways, not %d", c.name, got, c.want)
		}
	}
}
