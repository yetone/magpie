package imgmask

import (
	"cmp"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/ppocr"
)

// Turn is the way a word's characters run in an image, in quarter turns
// clockwise: 0 left to right, 1 top to bottom, 2 right to left (upside
// down), 3 bottom to top. What is painted over a value and drawn in its
// place is worked out as if the image were turned for them to run left to
// right (Up).
type Turn = ppocr.Turn

// up is w as Turn's Up has it.
func (w Word) up() Word {
	if w.Turn == 0 {
		return w
	}
	w.Box = w.Turn.Up(w.Box)
	e := make([]int, len(w.Edges))
	for i, x := range w.Edges {
		e[i] = w.Turn.Edge(x)
	}
	w.Edges = e
	return w
}

// turnedImage is an image as it is seen turned (Turn.Up), counted from its
// own corner: what is drawn on it is drawn on the image.
type turnedImage struct {
	image.Image
	way Turn
}

// seen is img turned for characters that run as way to run left to right.
func seen(img image.Image, way Turn) image.Image {
	if way == 0 {
		return img
	}
	return turnedImage{img, way}
}

func (v turnedImage) Bounds() image.Rectangle {
	b := v.Image.Bounds()
	return v.way.Up(b.Sub(b.Min)).Add(v.way.Shift(b.Size()))
}

// under is the image's pixel under the turned one's (x, y).
func (v turnedImage) under(x, y int) image.Point {
	b := v.Image.Bounds()
	p := image.Pt(x, y).Sub(v.way.Shift(b.Size()))
	return v.way.Down(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}).Min.Add(b.Min)
}

func (v turnedImage) At(x, y int) color.Color {
	p := v.under(x, y)
	return v.Image.At(p.X, p.Y)
}

func (v turnedImage) Set(x, y int, c color.Color) {
	p := v.under(x, y)
	v.Image.(draw.Image).Set(p.X, p.Y, c)
}

// inOrder is lines in the order they are read in: a reader gives them top
// to bottom, so one page's lines that lie on their side came in the order
// of where each begins, and those of a page upside down from its last to
// its first. A value written over several lines, or named by the one
// before it, is found only where they follow each other. Those that lie
// one way are put together, the way most characters lie first; lines that
// all run left to right stay as they came.
func inOrder(lines []Line) []Line {
	var of [4][]Line
	var size [4]int
	for _, l := range lines {
		if len(l) == 0 {
			continue
		}
		t := l[0].Turn % 4
		of[t] = append(of[t], l)
		for _, w := range l {
			size[t] += utf8.RuneCountInString(w.Text)
		}
	}
	if len(of[1])+len(of[2])+len(of[3]) == 0 {
		return lines
	}
	ways := []Turn{0, 1, 2, 3}
	slices.SortStableFunc(ways, func(a, b Turn) int { return cmp.Compare(size[b], size[a]) })
	out := make([]Line, 0, len(lines))
	for _, t := range ways {
		if t != 0 {
			slices.SortStableFunc(of[t], func(a, b Line) int {
				p, q := t.Up(a[0].Box).Min, t.Up(b[0].Box).Min
				return cmp.Or(cmp.Compare(p.Y, q.Y), cmp.Compare(p.X, q.X))
			})
		}
		out = append(out, of[t]...)
	}
	return out
}
