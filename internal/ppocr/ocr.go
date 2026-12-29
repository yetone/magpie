// Package ppocr reads the text in an image with PaddleOCR's PP-OCR
// models, run here by a small ONNX interpreter of its own (onnx.go,
// ops.go) so it needs no library on the system: on Linux, in Docker and
// on Windows alike. A detection model (DB) finds each line's box, and a
// recognition model (CTC) reads the line in it.
package ppocr

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Word is a word read, with its box in the image's pixels.
type Word struct {
	Text string
	Box  image.Rectangle
	// Space says a space was before it on its line
	Space bool
	// Edges are where its characters (Text's runes) begin and end across
	// Box: len(Text's runes)+1 x positions, left to right, each between
	// two characters halfway from where the model read one to where it
	// read the next. Those of a turned word are along the way it runs: y
	// positions down or up, or x positions right to left
	Edges []int
	// Turn is the way its characters run
	Turn Turn
}

// Reader reads text with a detection and a recognition model. It is safe
// to use from several goroutines.
type Reader struct {
	det, rec *net
	chars    []string // the recognition model's classes, 0 CTC's blank
}

// New is a Reader of the detection and recognition models' ONNX files,
// the recognition model's characters read from its inference.yml.
func New(det, rec, recYAML []byte) (*Reader, error) {
	chars, err := dictOf(recYAML)
	if err != nil {
		return nil, err
	}
	d, err := newNet(det)
	if err != nil {
		return nil, fmt.Errorf("detection model: %w", err)
	}
	r, err := newNet(rec)
	if err != nil {
		return nil, fmt.Errorf("recognition model: %w", err)
	}
	return &Reader{det: d, rec: r, chars: chars}, nil
}

// dictOf is the classes of a recognition model's inference.yml: CTC's
// blank, the characters under PostProcess's character_dict, then a space.
func dictOf(yml []byte) ([]string, error) {
	lines := strings.Split(string(yml), "\n")
	i := slices.Index(lines, "  character_dict:")
	if i < 0 {
		return nil, errors.New("recognition model: no character_dict in inference.yml")
	}
	out := []string{""}
	for _, l := range lines[i+1:] {
		s, ok := strings.CutPrefix(strings.TrimSuffix(l, "\r"), "  - ")
		if !ok {
			break
		}
		if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
			s = strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		}
		out = append(out, s)
	}
	if len(out) < 2 {
		return nil, errors.New("recognition model: empty character_dict")
	}
	return append(out, " "), nil
}

// MaxSide is the longest side an image is looked at for lines in: a
// larger one is scaled down to it first. Text on a screen stays large
// enough to find at this size, and finding takes time by the pixel.
var MaxSide = 1920

// Detection's thresholds, PaddleOCR's own: a pixel is text over thresh,
// a region is a line when its pixels average over boxThresh, and it is
// grown by unclip times its area over its perimeter (DB shrank it so).
const (
	thresh    = 0.2
	boxThresh = 0.45
	unclip    = 1.4
)

// recH is the height a line is read at; recMinW the least width (the
// rest padded), as PaddleOCR reads one.
const (
	recH    = 48
	recMinW = 320
)

// A line is read at recH high, so its width there grows with how long
// it is for its height, and the recognition model's memory faster than
// that: on mote, a line read 12,000 wide took 307 MB, 48,000 wide 3.5
// GB and 192,000 wide 53 GB. Detection sees an image at least 32 high,
// so text a few pixels high in a wide image is found as one line: a
// 7680x4 image of text, a few KB, was one line 92,160 wide. A line wider
// than recMaxW is read in parts (spans) that overlap by recOver, so a
// word up to about 180 characters is whole in one of them, and an image
// whose lines come to more than recBudget is not read at all
// (ErrTooMuchText), which a caller takes as an image it couldn't read.
const (
	recMaxW   = 8192
	recOver   = 4608
	recBudget = 1 << 21
)

// ErrTooMuchText is an image whose lines would take more than recBudget
// to read.
var ErrTooMuchText = errors.New("the image has more text than is read")

// span is a part of line's box read on its own; first and last say its
// left and right edges are the box's, not a cut.
type span struct {
	box         image.Rectangle
	line        int
	first, last bool
}

// recWidth is the width box is read at.
func recWidth(box image.Rectangle) int {
	return max(1, int(math.Ceil(recH*float64(box.Dx())/float64(box.Dy()))))
}

// spans are the parts boxes are read in, line by line and left to right,
// and the width all of them are read at together.
func spans(boxes []image.Rectangle) ([]span, int) {
	var out []span
	total := 0
	for i, b := range boxes {
		if recWidth(b) <= recMaxW {
			out = append(out, span{b, i, true, true})
			total += max(recMinW, recWidth(b))
			continue
		}
		hh := b.Dy()
		w := max(2, recMaxW*hh/recH)
		step := max(1, w-recOver*hh/recH)
		for x := b.Min.X; ; x += step {
			s := span{image.Rect(x, b.Min.Y, min(x+w, b.Max.X), b.Max.Y), i, x == b.Min.X, x+w >= b.Max.X}
			out = append(out, s)
			total += max(recMinW, recWidth(s.box))
			if s.last {
				break
			}
		}
	}
	return out, total
}

// joined is each line's words out of its spans' (words[k] is spans[k]'s),
// every word once: one that reaches within a text height of a span's cut
// right edge is taken from the next span, where it is whole, and one
// already taken, which the next span reads again in their overlap, is
// left out there.
func joined(sp []span, words [][]Word, lines int) [][]Word {
	out := make([][]Word, lines)
	end := make([]int, lines)
	for k, s := range sp {
		line := out[s.line]
		for j, w := range words[k] {
			if !s.last && w.Box.Max.X > s.box.Max.X-s.box.Dy() {
				break
			}
			if !s.first {
				if len(line) > 0 && (w.Box.Min.X+w.Box.Max.X)/2 <= end[s.line] {
					continue
				}
				// the first word this span adds had none before it here
				w.Space = len(line) > 0 && (w.Space || j == 0)
			}
			line = append(line, w)
			end[s.line] = max(end[s.line], w.Box.Max.X)
		}
		out[s.line] = line
	}
	return out
}

// Read is img's lines, top to bottom, each a list of its words.
//
// A line is looked for whichever way it lies, but read left to right: one
// on its side or upside down was read as a few wrong characters, and what
// it said was nowhere in the image's text. The model says how sure it is
// of each character, and that tells the ways apart (0.97 and up for a line
// read the way it runs, 0.75 and down for one that isn't), so a line that
// may run another way is read that way too, and the surest reading kept.
func (r *Reader) Read(img *image.RGBA) ([][]Word, error) {
	boxes, err := r.find(img)
	if err != nil {
		return nil, err
	}
	best, err := r.readAs(img, boxes, 0)
	if err != nil {
		return nil, err
	}
	var again [4][]int // the boxes read again, by the way they are
	for i, b := range boxes {
		for _, t := range best[i].ways(b) {
			again[t] = append(again[t], i)
		}
	}
	for t, is := range again {
		if len(is) == 0 {
			continue
		}
		turned := make([]image.Rectangle, len(is))
		for j, i := range is {
			turned[j] = Turn(t).Up(boxes[i])
		}
		got, err := r.readAs(img, turned, Turn(t))
		if err != nil {
			return nil, err
		}
		for j, i := range is {
			if got[j].score() > max(best[i].score(), 0) {
				best[i] = got[j]
			}
		}
	}
	var lines [][]Word
	for _, l := range best {
		if len(l.words) > 0 {
			lines = append(lines, l.words)
		}
	}
	return lines, nil
}

// reading is a line as it was read one way: its words, how many characters
// they are, and how sure the model was of each (0 to 1), added up.
type reading struct {
	words []Word
	n     int
	sum   float64
}

// score is how much is sure in l: the more characters, and the surer each,
// the more; one no surer than not counts against it.
func (l reading) score() float64 { return l.sum - float64(l.n)/2 }

// ways are the other ways the line in box b, read left to right as l, may
// run: up or down where b is taller than it is wide, upside down where it
// is wider and the model wasn't sure of l. One about as wide as it is tall
// is a character or two.
func (l reading) ways(b image.Rectangle) []Turn {
	sure := l.n > 0 && l.sum >= 0.9*float64(l.n)
	switch w, h := b.Dx(), b.Dy(); {
	case h >= 3*w || 2*h >= 3*w && !sure: // a 1 or an l is tall too
		return []Turn{1, 3}
	case 2*w >= 3*h && !sure:
		return []Turn{2}
	}
	return nil
}

// readAs is the lines in boxes, as t.Up has them, each read the way t says.
func (r *Reader) readAs(img *image.RGBA, boxes []image.Rectangle, t Turn) ([]reading, error) {
	sp, total := spans(boxes)
	if total > recBudget {
		return nil, ErrTooMuchText
	}
	got := make([]reading, len(sp))
	errs := make([]error, len(sp))
	// lines are read a few at a time: each one's ops are split over the
	// cores too, but a short line's barely are
	sem := make(chan struct{}, max(1, min(4, workers/2)))
	var wg sync.WaitGroup
	for k, s := range sp {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			got[k], errs[k] = r.line(img, s.box, t)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	words := make([][]Word, len(sp))
	out := make([]reading, len(boxes))
	for k, s := range sp {
		words[k] = got[k].words
		out[s.line].n += got[k].n
		out[s.line].sum += got[k].sum
	}
	for i, l := range joined(sp, words, len(boxes)) {
		if t != 0 {
			for j := range l {
				l[j].Box, l[j].Turn = t.Down(l[j].Box), t
				for k, e := range l[j].Edges {
					l[j].Edges[k] = t.Edge(e)
				}
			}
		}
		out[i].words = l
	}
	return out, nil
}

// find is the boxes of img's lines, in img's pixels, sorted top to
// bottom and then left to right.
func (r *Reader) find(img *image.RGBA) ([]image.Rectangle, error) {
	b := img.Rect
	w, h := b.Dx(), b.Dy()
	if w < 4 || h < 4 {
		return nil, nil
	}
	s := min(1, float64(MaxSide)/float64(max(w, h)))
	rw := max(32, int(math.Round(float64(w)*s/32))*32)
	rh := max(32, int(math.Round(float64(h)*s/32))*32)
	x := newTensor(1, 3, rh, rw)
	// ImageNet's mean and deviation, in B, G, R order as PaddleOCR's
	// images are
	resample(img, b, rw, rh, rw, x.F, [3]float32{0.485, 0.456, 0.406}, [3]float32{0.229, 0.224, 0.225})
	p, err := r.det.run(x)
	if err != nil {
		return nil, err
	}
	if len(p.F) != rw*rh {
		return nil, fmt.Errorf("detection model gave %v for %dx%d", p.Shape, rw, rh)
	}
	sx, sy := float64(w)/float64(rw), float64(h)/float64(rh)
	var out []image.Rectangle
	for _, c := range regions(p.F, rw, rh) {
		bw, bh := c.x1-c.x0+1, c.y1-c.y0+1
		if min(bw, bh) < 3 || c.sum/float64(c.n) < boxThresh {
			continue
		}
		d := float64(bw*bh) * unclip / float64(2*(bw+bh))
		x0, y0 := float64(c.x0)-d, float64(c.y0)-d
		x1, y1 := float64(c.x1+1)+d, float64(c.y1+1)+d
		if min(x1-x0, y1-y0) < 5 {
			continue
		}
		box := image.Rect(int(math.Floor(x0*sx)), int(math.Floor(y0*sy)), int(math.Ceil(x1*sx)), int(math.Ceil(y1*sy))).Add(b.Min).Intersect(b)
		if box.Dx() >= 2 && box.Dy() >= 2 {
			out = append(out, box)
		}
	}
	slices.SortFunc(out, func(a, b image.Rectangle) int {
		if a.Min.Y != b.Min.Y {
			return a.Min.Y - b.Min.Y
		}
		return a.Min.X - b.Min.X
	})
	return out, nil
}

// region is a connected run of text pixels: its bounds, how many and
// their probabilities' sum.
type region struct {
	x0, y0, x1, y1, n int
	sum               float64
}

// regions are the 4-connected regions of p (w×h) over thresh.
func regions(p []float32, w, h int) []region {
	seen := make([]bool, len(p))
	var out []region
	var stack []int
	for i, v := range p {
		if v <= thresh || seen[i] {
			continue
		}
		c := region{x0: i % w, y0: i / w, x1: i % w, y1: i / w}
		seen[i] = true
		stack = append(stack[:0], i)
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := j%w, j/w
			c.n++
			c.sum += float64(p[j])
			c.x0, c.x1 = min(c.x0, x), max(c.x1, x)
			c.y0, c.y1 = min(c.y0, y), max(c.y1, y)
			for _, k := range [4]int{j - 1, j + 1, j - w, j + w} {
				switch {
				case k == j-1 && x == 0, k == j+1 && x == w-1, k < 0, k >= len(p):
					continue
				}
				if !seen[k] && p[k] > thresh {
					seen[k] = true
					stack = append(stack, k)
				}
			}
		}
		out = append(out, c)
	}
	return out
}

// line reads the line in box, as way.Up has it: its words, there too, each
// CJK character a word of its own (they are written with no spaces between
// words).
func (r *Reader) line(img *image.RGBA, box image.Rectangle, way Turn) (reading, error) {
	ww := box.Dx()
	rw := recWidth(box)
	width := max(recMinW, rw)
	x := newTensor(1, 3, recH, width)
	lineIn(img, box, way, rw, width, x.F)
	p, err := r.rec.run(x)
	if err != nil {
		return reading{}, err
	}
	if len(p.Shape) != 3 || p.Shape[2] != len(r.chars) {
		return reading{}, fmt.Errorf("recognition model gave %v for %d characters", p.Shape, len(r.chars))
	}
	steps, classes := p.Shape[1], p.Shape[2]
	// a step's width, in box pixels
	step := float64(width) / float64(steps) * float64(ww) / float64(rw)
	var chars []char
	var sure []float32 // how sure the model was of each, at its surest step
	prev := 0
	for t := 0; t < steps; t++ {
		row := p.F[t*classes : (t+1)*classes]
		k := 0
		for j, v := range row {
			if v > row[k] {
				k = j
			}
		}
		switch {
		case k != 0 && k != prev:
			chars, sure = append(chars, char{k, t, t}), append(sure, row[k])
		case k != 0:
			chars[len(chars)-1].t1 = t
			sure[len(sure)-1] = max(sure[len(sure)-1], row[k])
		}
		prev = k
	}
	var words []Word
	var cur strings.Builder
	var in []char // the word's characters
	space := false
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		first, last := in[0], in[len(in)-1]
		x0 := box.Min.X + int(math.Floor(float64(first.t0)*step))
		x1 := box.Min.X + int(math.Ceil(float64(last.t1+1)*step))
		b := image.Rect(x0, box.Min.Y, x1, box.Max.Y).Intersect(box)
		words = append(words, Word{
			Text:  cur.String(),
			Box:   b,
			Space: space && len(words) > 0,
			Edges: r.edges(in, b, box.Min.X, step),
		})
		cur.Reset()
		in = in[:0]
		space = false
	}
	for _, c := range chars {
		s := r.chars[c.k]
		switch {
		case strings.TrimSpace(s) == "":
			flush()
			space = true
		case unspaced(s):
			flush()
			cur.WriteString(s)
			in = append(in, c)
			flush()
		default:
			cur.WriteString(s)
			in = append(in, c)
		}
	}
	flush()
	l := reading{words: words, n: len(chars)}
	for _, v := range sure {
		l.sum += float64(v)
	}
	return l, nil
}

// char is a character the recognition model read: its class, and the
// first and last of the steps it was read at.
type char struct{ k, t0, t1 int }

// edges are a word's Edges, of its characters cs as the model read them
// (steps of step pixels from x): each character from halfway between the
// step the one before it ended at and the step it starts at, to halfway
// to the next one's, the first from b's left and the last to its right.
// A class of more than one rune is split evenly among them.
func (r *Reader) edges(cs []char, b image.Rectangle, x int, step float64) []int {
	e := make([]int, 1, len(cs)+1)
	e[0] = b.Min.X
	for i, c := range cs {
		lo := float64(b.Min.X)
		if i > 0 {
			lo = float64(x) + float64(cs[i-1].t1+1+c.t0)*step/2
		}
		hi := float64(b.Max.X)
		if i < len(cs)-1 {
			hi = float64(x) + float64(c.t1+1+cs[i+1].t0)*step/2
		}
		n := utf8.RuneCountInString(r.chars[c.k])
		for k := 1; k <= n; k++ {
			v := int(math.Round(lo + (hi-lo)*float64(k)/float64(n)))
			e = append(e, min(max(v, b.Min.X), b.Max.X))
		}
	}
	return e
}

// unspaced says s is a character of a script written without spaces
// between words.
func unspaced(s string) bool {
	for _, r := range s {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}
	return false
}

// resample scales src's pixels in img to w×h by bilinear filtering (as
// OpenCV's resize does, from pixel centres) into dst, a 3×h×stride
// planar image in B, G, R order, each value (v/255 - mean)/std. Columns
// from w to stride are left as they are (0: the padding).
func resample(img *image.RGBA, src image.Rectangle, w, h, stride int, dst []float32, mean, std [3]float32) {
	sw, sh := src.Dx(), src.Dy()
	type tap struct {
		i0, i1 int
		f      float32
	}
	taps := func(n, sn int) []tap {
		out := make([]tap, n)
		scale := float64(sn) / float64(n)
		for d := range out {
			s := (float64(d)+0.5)*scale - 0.5
			i := int(math.Floor(s))
			f := float32(s - float64(i))
			switch {
			case i < 0:
				i, f = 0, 0
			case i >= sn-1:
				i, f = sn-1, 0
			}
			out[d] = tap{i, min(i+1, sn-1), f}
		}
		return out
	}
	xs, ys := taps(w, sw), taps(h, sh)
	var k, o [3]float32
	for c := range 3 {
		k[c] = 1 / (255 * std[c])
		o[c] = -mean[c] / std[c]
	}
	plane := h * stride
	parallel(h, w*24, func(lo, hi int) {
		for y := lo; y < hi; y++ {
			ty := ys[y]
			r0 := img.Pix[(src.Min.Y-img.Rect.Min.Y+ty.i0)*img.Stride+(src.Min.X-img.Rect.Min.X)*4:]
			r1 := img.Pix[(src.Min.Y-img.Rect.Min.Y+ty.i1)*img.Stride+(src.Min.X-img.Rect.Min.X)*4:]
			for x, tx := range xs {
				a, b := tx.i0*4, tx.i1*4
				for c := range 3 {
					ch := 2 - c // B is RGBA's third byte
					top := float32(r0[a+ch]) + (float32(r0[b+ch])-float32(r0[a+ch]))*tx.f
					bot := float32(r1[a+ch]) + (float32(r1[b+ch])-float32(r1[a+ch]))*tx.f
					dst[c*plane+y*stride+x] = (top+(bot-top)*ty.f)*k[c] + o[c]
				}
			}
		}
	})
}
