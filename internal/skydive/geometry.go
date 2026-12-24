package skydive

import "math"

// Rect is a display's place on the desktop, in points from the top left of
// the main display, as the Mac's mouse events count.
type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Contains says whether the point is on the display.
func (r Rect) Contains(x, y float64) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// Frame is the picture sent of a display: its size in pixels, and the
// display it shows. The Side pixels at its right, if any, show all displays
// small (strip.go).
type Frame struct {
	W, H    int
	Side    int
	Display Rect
}

// wide is how much of the picture's width shows its display.
func (f Frame) wide() int { return f.W - f.Side }

// maxSide and align shape the picture: no side longer than maxSide, each a
// multiple of align, as the encoder's blocks are.
const (
	maxSide = 1280
	align   = 16
)

// FrameFor is the picture a display of w by h points is sent as: its own
// shape, as large as maxSide lets it be.
func FrameFor(display Rect) Frame { return frameIn(display, maxSide) }

// frameIn is that no wider than wide.
func frameIn(display Rect, wide float64) Frame {
	scale := math.Min(1, math.Min(wide/display.W, maxSide/display.H))
	side := func(v, most float64) int {
		n := int(math.Round(v*scale/align)) * align
		return max(align, min(n, int(most)))
	}
	return Frame{W: side(display.W, wide), H: side(display.H, maxSide), Display: display}
}

// ToDesktop is the desktop point a pixel of the picture shows. Its second
// result is false for a pixel outside of what shows the display.
func (f Frame) ToDesktop(x, y float64) (px, py float64, ok bool) {
	if f.wide() <= 0 || f.H <= 0 || math.IsNaN(x) || math.IsNaN(y) || x < 0 || y < 0 || x > float64(f.wide()) || y > float64(f.H) {
		return 0, 0, false
	}
	// the last pixel's far edge is the next display's first point
	px = f.Display.X + math.Min(x*f.Display.W/float64(f.wide()), f.Display.W-1)
	py = f.Display.Y + math.Min(y*f.Display.H/float64(f.H), f.Display.H-1)
	return px, py, true
}

// ToPicture is the pixel of the picture a desktop point is at.
func (f Frame) ToPicture(px, py float64) (x, y float64) {
	return (px - f.Display.X) * float64(f.wide()) / f.Display.W, (py - f.Display.Y) * float64(f.H) / f.Display.H
}

// Scale is how many points one pixel of the picture spans.
func (f Frame) Scale() (sx, sy float64) {
	return f.Display.W / float64(f.wide()), f.Display.H / float64(f.H)
}

// Clamp keeps a point on the display.
func (f Frame) Clamp(px, py float64) (float64, float64) {
	d := f.Display
	return math.Max(d.X, math.Min(px, d.X+d.W-1)), math.Max(d.Y, math.Min(py, d.Y+d.H-1))
}
