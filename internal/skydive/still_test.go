package skydive

import (
	"testing"
	"time"
)

// TestStillness: a picture that changes a little is still, and one that
// changes more isn't, all at once or bit by bit.
func TestStillness(t *testing.T) {
	const w, h, stride = 1280, 720, 1280*4 + 64 // rows are padded
	px := make([]byte, stride*h)
	paint := func(x, y, dx, dy int, v byte) {
		for j := y; j < y+dy; j++ {
			for i := x; i < x+dx; i++ {
				copy(px[j*stride+i*4:], []byte{v, v, v, 255})
			}
		}
	}
	paint(0, 0, w, h, 240)
	var s stillness
	if d := s.since(); d >= 0 {
		t.Fatalf("still for %v with no picture", d)
	}
	// each picture comes a minute after the last, an hour ago
	at := time.Now().Add(-time.Hour)
	next := func() (changed bool) {
		at = at.Add(time.Minute)
		s.frame(px, stride, w, h, at)
		return s.at.Equal(at)
	}
	if !next() {
		t.Fatal("the first picture isn't one")
	}
	if d := s.since(); d < 58*time.Minute || d > time.Hour {
		t.Errorf("still for %v", d)
	}
	if next() {
		t.Error("the same picture is a change")
	}
	for i := range 6 { // a text cursor fades in and out, a spinner turns
		paint(300, 200, 3, 20, byte(240-40*i))
		paint(900, 400, 16, 16, byte(40*i))
		if next() {
			t.Error("a text cursor and a spinner are a change")
		}
	}
	// noise over the whole of it, as from a picture scaled again
	for i := range px {
		if i%4 != 3 {
			px[i] = max(4, px[i]) - byte(i%5)
		}
	}
	if next() {
		t.Error("what nobody sees is a change")
	}
	paint(100, 100, 300, 200, 30)
	if !next() {
		t.Error("a window that opened is none")
	}
	if next() {
		t.Error("a window that is there is a change")
	}
	// a bar that grows a little a picture
	n := 0
	for i := range 40 {
		paint(20*i, 600, 20, 24, 90)
		if next() {
			n++
		}
	}
	if n < 3 || n > 15 {
		t.Errorf("a bar that grew is %d changes", n)
	}
	s.forget()
	if s.since() >= 0 || !next() {
		t.Error("it still goes by the last display's picture")
	}
	// another size
	s.frame(px, stride, w/2, h/2, at.Add(time.Second))
	if !s.at.Equal(at.Add(time.Second)) {
		t.Error("a picture of another size is no change")
	}
}
