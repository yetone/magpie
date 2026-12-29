package ppocr

import "image"

// Turn is the way a line's characters run in an image, in quarter turns
// clockwise: 0 left to right, 1 top to bottom, 2 right to left (upside
// down) and 3 bottom to top.
//
// Up has the image turned so that they run left to right. Where a pixel is
// then is counted from the same corner, so it can be left of it or over
// it, and needs no image's size to be told.
type Turn uint8

// Up is where r is once the image is turned for characters that run as t
// to run left to right.
func (t Turn) Up(r image.Rectangle) image.Rectangle {
	switch t {
	case 1:
		return image.Rect(r.Min.Y, -r.Max.X, r.Max.Y, -r.Min.X)
	case 2:
		return image.Rect(-r.Max.X, -r.Max.Y, -r.Min.X, -r.Min.Y)
	case 3:
		return image.Rect(-r.Max.Y, r.Min.X, -r.Min.Y, r.Max.X)
	}
	return r
}

// Down is where r, as Up has it, is in the image.
func (t Turn) Down(r image.Rectangle) image.Rectangle {
	return ((4 - t) % 4).Up(r)
}

// Edge is a word's edge at x, as Up has it, in the image, and the other
// way round: where it is along the way the characters run.
func (t Turn) Edge(x int) int {
	if t == 2 || t == 3 {
		return -x
	}
	return x
}

// Shift is what is added to where Up has something in an image of size s,
// to count it from the turned image's own corner.
func (t Turn) Shift(s image.Point) image.Point {
	switch t {
	case 1:
		return image.Pt(0, s.X)
	case 2:
		return s
	case 3:
		return image.Pt(s.Y, 0)
	}
	return image.Point{}
}

// lineIn is the line in box, as t.Up has it, scaled to rw×recH into dst, a
// 3×recH×stride planar image, as resample does: read off the image where
// it lies, with no turned copy of it made.
func lineIn(img *image.RGBA, box image.Rectangle, t Turn, rw, stride int, dst []float32) {
	half := [3]float32{0.5, 0.5, 0.5}
	if t == 0 {
		resample(img, box, rw, recH, stride, dst, half, half)
		return
	}
	w, h := rw, recH
	if t&1 == 1 {
		w, h = h, w
	}
	lies := make([]float32, 3*w*h)
	resample(img, t.Down(box), w, h, w, lies, half, half)
	// (x, y) is at first + x·right + y·down of a plane of lies
	var first, right, down int
	switch t {
	case 1:
		first, right, down = w-1, w, -1
	case 2:
		first, right, down = w*h-1, -1, -w
	case 3:
		first, right, down = (h-1)*w, -w, 1
	}
	for c := range 3 {
		from, to := lies[c*w*h:][:w*h], dst[c*recH*stride:]
		for y := range recH {
			for x := range rw {
				to[y*stride+x] = from[first+x*right+y*down]
			}
		}
	}
}
