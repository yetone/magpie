package gateway

import (
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestCapturedBodyGrowsToTheLimit: a long reply's capture, written in
// pieces of every size a stream comes in, is its first callBodyLimit
// bytes, cut; once the pool has its pages, it allocates little more than
// the text it gives (a buffer doubled to the limit allocated ~510 KiB
// before, and a bytes.Buffer ~950 KiB before that), and text again
// allocates nothing.
func TestCapturedBodyGrowsToTheLimit(t *testing.T) {
	reply := []byte(strings.Repeat("data: {\"type\":\"content_block_delta\"}\n\n", 300<<10/38))
	for _, piece := range []int{1 << 10, 4 << 10, 16 << 10, 100 << 10, len(reply)} {
		var c capturedBody
		var text string
		capture := func() {
			c = capturedBody{}
			for i := 0; i < len(reply); i += piece {
				c.add(reply[i:min(i+piece, len(reply))])
			}
			text = c.text()
		}
		capture() // the pool has the pages
		// the least of three runs: TotalAlloc counts what every goroutine
		// the package left running allocates too (#10143)
		n := allocBytes(capture)
		if text != string(reply[:callBodyLimit]) || !c.truncated {
			t.Fatalf("pieces of %d: %d bytes, truncated %v, want the first %d, truncated", piece, len(text), c.truncated, callBodyLimit)
		}
		if bound := uint64(callBodyLimit + 64<<10); n > bound && !raceOn {
			t.Errorf("pieces of %d: %d bytes allocated, want at most %d", piece, n, bound)
		}
		if n := testenv.AllocsPerRun(20, func() { _ = c.text() }); n != 0 && !raceOn {
			t.Errorf("pieces of %d: text of a full capture allocates %.0f, want 0", piece, n)
		}
	}
}

// TestCapturedTextNeverChanges: text taken while a reply is still being
// captured keeps what it said whatever is added after, and what is added
// after it is captured on from it, in pieces of every size.
func TestCapturedTextNeverChanges(t *testing.T) {
	for _, first := range []int{0, 100, 4 << 10, capturePage, 60 << 10, 100 << 10, callBodyLimit} {
		for _, piece := range []int{1, 1000, capturePage, 70 << 10} {
			var c capturedBody
			c.add([]byte(strings.Repeat("a", first)))
			was := c.text()
			if n := testenv.AllocsPerRun(10, func() { _ = c.text() }); n != 0 && !raceOn {
				t.Errorf("first %d: text again allocates %.0f, want 0", first, n)
			}
			more := strings.Repeat("b", 70<<10) + strings.Repeat("c", 300<<10)
			if piece == 1 {
				more = more[:3000]
			}
			for i := 0; i < len(more); i += piece {
				c.add([]byte(more[i:min(i+piece, len(more))]))
			}
			if was != strings.Repeat("a", first) {
				t.Fatalf("first %d, pieces of %d: text taken early changed", first, piece)
			}
			want := (strings.Repeat("a", first) + more)[:min(first+len(more), callBodyLimit)]
			if got := c.text(); got != want {
				t.Fatalf("first %d, pieces of %d: %d bytes captured, want %d", first, piece, len(got), len(want))
			}
			if string(c.bytes()) != want || c.truncated != (first+len(more) > callBodyLimit) {
				t.Fatalf("first %d, pieces of %d: bytes differ or truncated %v", first, piece, c.truncated)
			}
		}
	}
}

// TestCapturedPagesApartAtOnce: replies captured at once, their pages
// coming back to the pool and out again for another, each keep their own
// bytes, the text given first included.
func TestCapturedPagesApartAtOnce(t *testing.T) {
	var wg sync.WaitGroup
	bad := make(chan string, 16)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 200 {
				fill := strings.Repeat(string(rune('a'+(g+i)%26)), 1+(g*7919+i*104729)%(300<<10))
				var c capturedBody
				for j := 0; j < len(fill); j += 4 << 10 {
					c.add([]byte(fill[j:min(j+4<<10, len(fill))]))
				}
				got := c.text()
				var d capturedBody
				d.add([]byte(strings.Repeat("z", 100<<10)))
				_ = d.text()
				if want := fill[:min(len(fill), callBodyLimit)]; got != want {
					bad <- "a capture's text was written over"
					return
				}
			}
		}()
	}
	wg.Wait()
	close(bad)
	for m := range bad {
		t.Fatal(m)
	}
}
