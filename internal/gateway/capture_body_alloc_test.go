package gateway

import (
	"strings"
	"testing"
)

// TestCapturedBodyGrowsToTheLimit: a long reply's capture, written in
// pieces of every size a stream comes in, is its first callBodyLimit
// bytes, cut; it allocates at most twice the limit growing to it (a
// bytes.Buffer grew past it and its string copied it again, ~950 KiB), and
// its text shares those bytes.
func TestCapturedBodyGrowsToTheLimit(t *testing.T) {
	reply := []byte(strings.Repeat("data: {\"type\":\"content_block_delta\"}\n\n", 300<<10/38))
	for _, piece := range []int{1 << 10, 4 << 10, 16 << 10, 100 << 10, len(reply)} {
		var c capturedBody
		var text string
		// the least of three runs: TotalAlloc counts what every goroutine
		// the package left running allocates too (#10143)
		n := allocBytes(func() {
			c = capturedBody{}
			for i := 0; i < len(reply); i += piece {
				c.add(reply[i:min(i+piece, len(reply))])
			}
			text = c.text()
		})
		if text != string(reply[:callBodyLimit]) || !c.truncated {
			t.Fatalf("pieces of %d: %d bytes, truncated %v, want the first %d, truncated", piece, len(text), c.truncated, callBodyLimit)
		}
		// doubling to the limit: under twice it, and a piece more when a
		// piece is large
		bound := uint64(2 * callBodyLimit)
		if piece > 16<<10 {
			bound += uint64(min(piece, callBodyLimit))
		}
		if n > bound && !raceOn {
			t.Errorf("pieces of %d: %d bytes allocated, want at most %d", piece, n, bound)
		}
		if n := testing.AllocsPerRun(20, func() { _ = c.text() }); n != 0 && !raceOn {
			t.Errorf("pieces of %d: text of a full capture allocates %.0f, want 0", piece, n)
		}
	}
}

// TestCapturedTextNeverChanges: text taken while a reply is still being
// captured keeps what it said, shared or copied, whatever is added after;
// one with much more room behind it than it uses is a copy of its own.
func TestCapturedTextNeverChanges(t *testing.T) {
	for _, first := range []int{100, 4 << 10, 60 << 10, 100 << 10, callBodyLimit} {
		var c capturedBody
		c.add([]byte(strings.Repeat("a", first)))
		was := c.text()
		shared := cap(c.buf)-len(c.buf) <= len(c.buf)/8
		want := map[bool]float64{false: 1, true: 0}[shared]
		if n := testing.AllocsPerRun(10, func() { _ = c.text() }); n != want && !raceOn {
			t.Errorf("first %d: text allocates %.0f, want %.0f (shared %v)", first, n, want, shared)
		}
		if first == 100 && shared {
			t.Fatalf("a capture with room to spare is shared: the copy is not tested")
		}
		c.add([]byte(strings.Repeat("b", 70<<10)))
		c.add([]byte(strings.Repeat("c", 300<<10)))
		if was != strings.Repeat("a", first) {
			t.Errorf("first %d (shared %v): text taken early changed", first, shared)
		}
		if want := min(first+370<<10, callBodyLimit); len(c.text()) != want {
			t.Errorf("first %d: %d bytes captured, want %d", first, len(c.text()), want)
		}
	}
}
