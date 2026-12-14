package gateway

import (
	"strings"
	"sync"
	"testing"
)

// joinPoolPrefix is text deltas past the stack's 1 KiB, so a write
// holding it is read in a buffer from joinPool.
var joinPoolPrefix = strings.Repeat("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello there, how are you today?\"}}\n\n", 24)

// TestJoinedWritesSeeAcrossTheCut: a stream's end and a tool call, cut
// anywhere among writes larger than the stack's buffer, are seen as in one
// write, while the buffers they are read in go back to the pool and come
// out again for the next write; a stream with neither is seen as neither.
func TestJoinedWritesSeeAcrossTheCut(t *testing.T) {
	call := "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\": \"tool_use\",\"id\":\"toolu_1\",\"name\":\"Bash\",\"input\":{}}}\n\n"
	stop := "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	for _, c := range []struct {
		name, stream      string
		saw, ended, hEnds bool
	}{
		{"call and stop", joinPoolPrefix + call + joinPoolPrefix + stop, true, true, true},
		{"text only", joinPoolPrefix + joinPoolPrefix, false, false, false},
	} {
		for cut := 1; cut < len(c.stream); cut++ {
			s := &toolScan{}
			h := &holdWriter{}
			for _, w := range []string{c.stream[:cut], c.stream[cut:]} {
				s.add([]byte(w))
				h.see([]byte(w))
			}
			if s.saw != c.saw || s.ended != c.ended || h.ended != c.hEnds {
				t.Fatalf("%s cut at %d: scan saw %v ended %v, hold ended %v; want %v %v %v",
					c.name, cut, s.saw, s.ended, h.ended, c.saw, c.ended, c.hEnds)
			}
		}
	}
}

// TestJoinedWritesAllocateNothing: a write larger than the stack's buffer
// is read with no allocation once the pool has one its size; each took a
// new buffer of its size before.
func TestJoinedWritesAllocateNothing(t *testing.T) {
	w := []byte(strings.Repeat(joinPoolPrefix, 2))
	if len(w) < 4<<10 {
		t.Fatalf("a %d-byte write: not past the stack", len(w))
	}
	var s toolScan
	h := &holdWriter{}
	s.add(w)
	h.see(w)
	if n := testing.AllocsPerRun(50, func() { s.add(w) }); n != 0 && !raceOn {
		t.Errorf("toolScan: %.0f allocations a %d-byte write, want 0", n, len(w))
	}
	if n := testing.AllocsPerRun(50, func() { h.see(w) }); n != 0 && !raceOn {
		t.Errorf("holdWriter: %.0f allocations a %d-byte write, want 0", n, len(w))
	}
}

// TestJoinedWritesApartAtOnce: replies read at once each see their own
// writes, their calls and their ends; a buffer is back in the pool only once its write is read.
func TestJoinedWritesApartAtOnce(t *testing.T) {
	call := []byte(joinPoolPrefix + "data: {\"type\":\"content_block_start\",\"content_block\":{\"type\":\"tool_use\"}}\n\n" + joinPoolPrefix + "data: {\"type\":\"message_stop\"}\n\n")
	text := []byte(joinPoolPrefix + joinPoolPrefix + joinPoolPrefix)
	var wg sync.WaitGroup
	bad := make(chan string, 16)
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 300 {
				w, want := text, false
				if g%2 == 0 {
					w, want = call, true
				}
				var s toolScan
				s.add(w)
				h := &holdWriter{}
				h.see(w)
				if s.saw != want || h.ended != want {
					bad <- "a reply saw another's call, or missed its own"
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
