package ppocr

import (
	"fmt"
	"image"
	"slices"
	"testing"
)

// A line wider than recMaxW is read in spans none wider than it, from
// the box's left edge to its right: the 7680x4 image of text detection
// found as one line 92,160 wide, and the widths around it.
func TestLongLineReadInSpans(t *testing.T) {
	for _, b := range []image.Rectangle{
		image.Rect(0, 0, 7680, 4), image.Rect(3, 10, 61443, 12), image.Rect(0, 0, 1920, 30),
		image.Rect(0, 0, 400000, 9), image.Rect(5, 5, 5+recMaxW*7/recH, 12),
	} {
		sp, total := spans([]image.Rectangle{b})
		if total > 0 && len(sp) == 0 {
			t.Fatalf("%v: no spans", b)
		}
		at := b.Min.X
		for k, s := range sp {
			if w := recWidth(s.box); w > recMaxW {
				t.Errorf("%v: span %d %v is read %d wide, more than %d", b, k, s.box, w, recMaxW)
			}
			if s.box.Min.X > at || s.box.Min.Y != b.Min.Y || s.box.Max.Y != b.Max.Y {
				t.Fatalf("%v: span %d %v leaves %d..%d out", b, k, s.box, at, s.box.Min.X)
			}
			if s.first != (k == 0) || s.last != (k == len(sp)-1) {
				t.Errorf("%v: span %d first %v last %v", b, k, s.first, s.last)
			}
			at = s.box.Max.X
		}
		if at != b.Max.X {
			t.Errorf("%v: spans end at %d", b, at)
		}
		if recWidth(b) <= recMaxW && len(sp) != 1 {
			t.Errorf("%v: a line %d wide is read in %d spans", b, recWidth(b), len(sp))
		}
	}
}

// An image whose lines come to more than recBudget is not read: the
// widest a 64M-pixel image can make one line (16M by 4) would be read
// 192M wide, in parts or not.
func TestTooMuchTextNotRead(t *testing.T) {
	_, total := spans([]image.Rectangle{image.Rect(0, 0, 16<<20, 4)})
	if total <= recBudget {
		t.Fatalf("a 16Mx4 line comes to %d, within %d", total, recBudget)
	}
	lines := make([]image.Rectangle, 60)
	for i := range lines {
		lines[i] = image.Rect(0, i*20, 1920, i*20+16)
	}
	if _, total := spans(lines); total > recBudget {
		t.Fatalf("a 1920-wide screen of 60 lines comes to %d, over %d", total, recBudget)
	}
}

// joined gives each word of a line read in spans once and whole: one
// cut at a span's edge is taken from the span where it is whole, one in
// two spans' overlap once, up to a word about 180 characters long, at
// every place along the line a cut can fall.
func TestSpansJoinedWordsOnce(t *testing.T) {
	const hh = 6
	cw := hh / 2 // a character's width
	for shift := 0; shift < 4*recMaxW*hh/recH; shift += 7 {
		// words of 3 to 180 characters, a space apart, over a line long
		// enough for several spans
		var truth []Word
		x := shift
		for i := 0; x < 12*recMaxW*hh/recH; i++ {
			n := []int{3, 12, 40, 180, 7, 64}[i%6]
			text := fmt.Sprintf("w%d-", i)
			for len(text) < n {
				text += "x"
			}
			n = len(text)
			truth = append(truth, Word{Text: text, Box: image.Rect(x, 0, x+n*cw, hh), Space: i > 0})
			x += n*cw + 2*cw
		}
		box := image.Rect(0, 0, x, hh)
		sp, _ := spans([]image.Rectangle{box})
		if len(sp) < 3 {
			t.Fatalf("%d spans", len(sp))
		}
		words := make([][]Word, len(sp))
		for k, s := range sp {
			for _, w := range truth {
				in := w.Box.Intersect(s.box)
				if in.Empty() {
					continue
				}
				// the part of the word in the span, as it is read there
				lo, hi := (in.Min.X-w.Box.Min.X)/cw, (in.Max.X-w.Box.Min.X+cw-1)/cw
				seen := Word{Text: w.Text[lo:hi], Box: in, Space: w.Space}
				if len(words[k]) == 0 {
					seen.Space = false
				}
				words[k] = append(words[k], seen)
			}
		}
		got := joined(sp, words, 1)[0]
		same := func(a, b Word) bool { return a.Text == b.Text && a.Box == b.Box && a.Space == b.Space }
		if !slices.EqualFunc(got, truth, same) {
			for i := range max(len(got), len(truth)) {
				var g, w Word
				if i < len(got) {
					g = got[i]
				}
				if i < len(truth) {
					w = truth[i]
				}
				if !same(g, w) {
					t.Fatalf("shift %d: word %d is %q %v %v, want %q %v %v (%d words, want %d)", shift, i, g.Text, g.Box, g.Space, w.Text, w.Box, w.Space, len(got), len(truth))
				}
			}
		}
	}
}
