// Package shrink makes a window's screenshot small enough to come with every
// answer of Magpie Browser's: a JPEG as wide as the caller says, from the
// JPEG the browser made.
//
// image/jpeg and x/image/draw do the same in three steps, and spent most of
// their work and memory on samples the small picture hasn't: a 2880 by 1800
// window is 7.8 MB decoded, then 2.6 MB scaled down to 1024. Here each block
// is decoded at the size nearest the small picture's (jpeg.go), its planes
// are scaled as they are, brightness and colours, and what it takes is kept
// for the next one.
package shrink

import (
	"image"
	"image/jpeg"
	"math"
	"sync"

	"github.com/yetone/magpie/internal/shelf"
)

// work is what one picture takes.
type work struct {
	pic   picture
	small [3][]byte
	// across is what each sample of a row is made of; rows are the four
	// rows of a plane last made as wide as the small picture
	across []taps
	rows   [4][]int32
	out    sink
}

// works keep what a picture took for the next.
var works = shelf.Of[work]{New: func() *work { return new(work) }}

// JPEG appends to dst the JPEG src as a JPEG width wide and as high as that
// makes it, of quality (1 to 100). It is false, with dst as it was, for a
// picture no wider than width and for one this package doesn't read, which
// image/jpeg may: a progressive one, a grey one, one cut short.
func JPEG(dst, src []byte, width, quality int) ([]byte, bool) {
	w := works.Get()
	defer works.Put(w)
	p := &w.pic
	defer func() { p.b = nil }()
	if width < 1 || !p.header(src) || p.w <= width {
		return dst, false
	}
	hmax, vmax := p.comps[0].h, p.comps[0].v
	height := max(1, p.h*width/p.w)
	cw, ch := (width+1)/2, (height+1)/2
	for i := range p.comps {
		c := &p.comps[i]
		across := width
		if i > 0 {
			across = cw
		}
		if c.k = kept(p.w*c.h, across*hmax); c.k == 0 {
			return dst, false
		}
	}
	if !p.decode() {
		return dst, false
	}
	for i := range p.comps {
		c := &p.comps[i]
		to := size{width, height}
		// how many of the plane's samples one of the small picture's is
		x := float64(p.w) / float64(width) * float64(c.k*c.h) / float64(8*hmax)
		y := float64(p.h) / float64(height) * float64(c.k*c.v) / float64(8*vmax)
		if i > 0 {
			to, x, y = size{cw, ch}, 2*x, 2*y
		}
		// the last sample that is of the picture, not of what fills its
		// last blocks
		in := size{(p.w*c.h*c.k + 8*hmax - 1) / (8 * hmax), (p.h*c.v*c.k + 8*vmax - 1) / (8 * vmax)}
		if in.w < 4 || in.h < 4 {
			return dst, false
		}
		w.scale(i, to, in, x, y)
	}
	w.out.b = dst
	err := jpeg.Encode(&w.out, &image.YCbCr{
		Y: w.small[0], Cb: w.small[1], Cr: w.small[2], YStride: width, CStride: cw,
		SubsampleRatio: image.YCbCrSubsampleRatio420, Rect: image.Rect(0, 0, width, height),
	}, &jpeg.Options{Quality: quality})
	out := w.out.b
	w.out.b = nil
	if err != nil {
		return dst, false
	}
	return out, true
}

type size struct{ w, h int }

// kept is how many samples of a block's eight are wanted for a plane from
// wide to be across: the fewest that are no fewer than across.
func kept(from, across int) int {
	k := (8*across + from - 1) / from
	if k > 8 {
		return 0
	}
	return k
}

// taps are the four samples of a line that one of the small picture is made
// of, from at on, and each one's part of it, in 1<<tapBits.
type taps struct {
	at int32
	by [4]int32
}

const tapBits = 8

// tapsOf is where sample x of the small picture, each d of a line of n (at
// least four), is, and what it is made of there: Catmull-Rom's curve, which
// keeps small text sharp where halfway between two samples would smear it.
func tapsOf(x int, d float64, n int) (t taps) {
	f := (float64(x)+0.5)*d - 0.5
	f = min(max(f, 0), float64(n-1))
	a := int(f)
	f -= float64(a)
	t.at = int32(min(max(a-1, 0), n-4))
	put := func(i int, part int32) {
		t.by[min(max(i, 0), n-1)-int(t.at)] += part
	}
	const one = 1 << tapBits
	before := int32(math.Round(one * f * (-0.5 + f*(1-0.5*f))))
	next := int32(math.Round(one * f * (0.5 + f*(2-1.5*f))))
	after := int32(math.Round(one * f * f * (-0.5 + 0.5*f)))
	put(a-1, before)
	put(a, one-before-next-after)
	put(a+1, next)
	put(a+2, after)
	return t
}

// scale makes the small picture's plane i of its decoded one, of which in
// is the picture.
func (w *work) scale(i int, to, in size, dx, dy float64) {
	c := &w.pic.comps[i]
	w.small[i] = room(w.small[i], to.w*to.h)
	if cap(w.across) < to.w {
		w.across = make([]taps, to.w)
	}
	across := w.across[:to.w]
	for x := range across {
		across[x] = tapsOf(x, dx, in.w)
	}
	for r := range w.rows {
		if cap(w.rows[r]) < to.w {
			w.rows[r] = make([]int32, to.w)
		}
		w.rows[r] = w.rows[r][:to.w]
	}
	made := 0 // the plane's rows made as wide as the small picture
	for y := range to.h {
		down := tapsOf(y, dy, in.h)
		at := int(down.at)
		for r := max(made, at); r < at+4; r++ {
			src, dst := c.plane[r*c.stride:][:c.stride], w.rows[r&3]
			for x := range dst {
				t := &across[x]
				s := src[t.at:][:4]
				dst[x] = int32(s[0])*t.by[0] + int32(s[1])*t.by[1] + int32(s[2])*t.by[2] + int32(s[3])*t.by[3]
			}
		}
		made = at + 4
		out := w.small[i][y*to.w:][:to.w]
		p, q, r, s := w.rows[at&3][:to.w], w.rows[(at+1)&3][:to.w], w.rows[(at+2)&3][:to.w], w.rows[(at+3)&3][:to.w]
		for x := range out {
			v := (p[x]*down.by[0] + q[x]*down.by[1] + r[x]*down.by[2] + s[x]*down.by[3] + 1<<(2*tapBits-1)) >> (2 * tapBits)
			if uint32(v) > 255 {
				v = ^(v >> 31) & 255
			}
			out[x] = byte(v)
		}
	}
}

// sink is the bytes written to it, with the methods that keep image/jpeg
// from a buffer of its own.
type sink struct{ b []byte }

func (s *sink) Write(b []byte) (int, error) { s.b = append(s.b, b...); return len(b), nil }
func (s *sink) WriteByte(c byte) error      { s.b = append(s.b, c); return nil }
func (s *sink) Flush() error                { return nil }

// wave[k][x][u] is wave u at sample x of k: cos((2x+1)uπ/2k)/2, and the
// first, the same everywhere, 1/√8.
var wave = sync.OnceValue(func() *[9][8][8]int32 {
	t := new([9][8][8]int32)
	for k := 1; k <= 8; k++ {
		for x := range k {
			for u := range k {
				f := math.Cos(float64((2*x+1)*u)*math.Pi/float64(2*k)) / 2
				if u == 0 {
					f = 1 / math.Sqrt(8)
				}
				t[k][x][u] = int32(math.Round(f * (1 << waveBits)))
			}
		}
	}
	return t
})
