package skydive

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
)

// With several displays the model is shown one of them and, in a strip at the
// right edge of its picture, a small picture of each, the one it is shown
// with a red line around it. A click on another there shows it that one: the
// Mac's own pointer never goes to the strip.

// strip is how much of the picture's width that takes.
const strip = 128

// Thumb is a display in the strip: where it is in the picture, in pixels, all
// of them even, as the picture's colours are by twos.
type Thumb struct {
	ID         uint32
	X, Y, W, H int
	On         bool // the one the model is shown
}

// shot is what the model is shown: a display and, where it may use them all,
// each of them small beside it.
type shot struct {
	Display
	frame Frame
	all   []Display // in the strip's order, nil when it is shown only this one
}

// shotOf is the shot of a display out of ds: of want when that is there, the
// one the user chose. With 0 all are to be seen, beginning with on, the one
// shown now. It is false with no display.
func shotOf(ds []Display, want, on uint32) (shot, bool) {
	if len(ds) == 0 {
		return shot{}, false
	}
	at := -1
	for i, d := range ds {
		if id := want; d.ID == id || id == 0 && d.ID == on {
			at = i
			break
		}
		if d.Main {
			at = i
		}
	}
	s := shot{Display: ds[max(at, 0)]}
	if s.frame = FrameFor(s.Rect); want == 0 && len(ds) > 1 {
		s.all, s.frame = ds, FrameBeside(s.Rect)
	}
	return s, true
}

func (s shot) same(o shot) bool {
	if s.Display != o.Display || s.frame != o.frame || len(s.all) != len(o.all) {
		return false
	}
	for i := range s.all {
		if s.all[i] != o.all[i] {
			return false
		}
	}
	return true
}

// FrameBeside is FrameFor with the strip at its right.
func FrameBeside(display Rect) Frame {
	f := frameIn(display, maxSide-strip)
	f.Side = strip
	f.W += strip
	return f
}

// thumbs is where the displays are in the strip of f: from its top down, each
// as large as the strip's width lets its longer side be, and all of them
// smaller when they wouldn't fit.
func (s shot) thumbs(f Frame) []Thumb {
	if f.Side == 0 || len(s.all) == 0 {
		return nil
	}
	gap := float64(f.Side) / 16
	most := float64(f.Side) - 2*gap
	high := 0.0
	for _, d := range s.all {
		high += most * d.H / math.Max(d.W, d.H)
	}
	fit := math.Min(1, (float64(f.H)-gap*float64(len(s.all)+1))/high)
	even := func(v float64) int { return int(v/2) * 2 }
	out := make([]Thumb, len(s.all))
	y := gap
	for i, d := range s.all {
		k := most * fit / math.Max(d.W, d.H)
		w, h := max(even(d.W*k), 2), max(even(d.H*k), 2)
		out[i] = Thumb{ID: d.ID, X: even(float64(f.W-f.Side) + (float64(f.Side)-float64(w))/2), Y: even(y), W: w, H: h, On: d.ID == s.ID}
		y += d.H*k + gap
	}
	return out
}

// InStrip says whether a pixel of the picture is in the strip.
func (f Frame) InStrip(x, y float64) bool {
	return f.Side > 0 && x > float64(f.wide()) && x <= float64(f.W) && y >= 0 && y <= float64(f.H)
}

// thumbAt is the display a pixel of f's strip belongs to: the room between
// two is halved between them.
func (s shot) thumbAt(f Frame, y float64) (uint32, bool) {
	half := float64(f.Side) / 32
	for _, t := range s.thumbs(f) {
		if y >= float64(t.Y)-half && y < float64(t.Y+t.H)+half {
			return t.ID, true
		}
	}
	return 0, false
}

// list says which displays there are, for the model to know them by: in the
// strip's order, where each is on the desktop, and how large 20 points of its
// text are in its picture.
func (s shot) list() string {
	var b strings.Builder
	b.WriteString("Display IDs in thumbnail order (left,top,right,bottom in desktop points):\n")
	for i, d := range s.all {
		f := FrameBeside(d.Rect)
		fmt.Fprintf(&b, "%d=(%.0f,%.0f,%.0f,%.0f) SIZE=%.1f\n", i+1, d.X, d.Y, d.X+d.W, d.Y+d.H, 20*float64(f.wide())/d.W)
	}
	return b.String()
}

// sviewID names the message to the server.
var sviewID = [16]byte{0x76, 0x8b, 0xb5, 0x8b, 0x6d, 0x65, 0x47, 0x3f, 0xa6, 0x8d, 'S', 'V', 'I', 'E', 'W', 1}

// sview is the message in each picture, with its start code, that says which
// of several displays it shows and where the pointer is: on which of them,
// and at which point of the desktop. It is nil with only one shown.
func (s shot) sview(x, y float64) []byte {
	if len(s.all) == 0 {
		return nil
	}
	var on, at byte
	for i, d := range s.all {
		if d.ID == s.ID {
			on = byte(i + 1)
		}
		if at == 0 && d.Contains(x, y) {
			at = byte(i + 1)
		}
	}
	if at == 0 { // just past an edge
		at = on
	}
	p := append(make([]byte, 0, 26), sviewID[:]...)
	p = append(p, on, at)
	p = binary.BigEndian.AppendUint32(p, uint32(int32(math.Floor(x))))
	p = binary.BigEndian.AppendUint32(p, uint32(int32(math.Floor(y))))
	return sei(p)
}
