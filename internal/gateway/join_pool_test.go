package gateway

import (
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// joinPoolPrefix is text deltas past the stack's 1 KiB, so a write
// holding it is read where it is, joined to the tail only at its start.
var joinPoolPrefix = strings.Repeat("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello there, how are you today?\"}}\n\n", 24)

// TestJoinedWritesSeeAcrossTheCut: a stream's end and a tool call, cut
// anywhere among writes larger than the stack's buffer, are seen as in one
// write; a stream with neither is seen as neither.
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
// is read with no allocation.
func TestJoinedWritesAllocateNothing(t *testing.T) {
	w := []byte(strings.Repeat(joinPoolPrefix, 2))
	if len(w) < 4<<10 {
		t.Fatalf("a %d-byte write: not past the stack", len(w))
	}
	var s toolScan
	h := &holdWriter{}
	s.add(w)
	h.see(w)
	if n := testenv.AllocsPerRun(50, func() { s.add(w) }); n != 0 && !raceOn {
		t.Errorf("toolScan: %.0f allocations a %d-byte write, want 0", n, len(w))
	}
	if n := testenv.AllocsPerRun(50, func() { h.see(w) }); n != 0 && !raceOn {
		t.Errorf("holdWriter: %.0f allocations a %d-byte write, want 0", n, len(w))
	}
}

// TestJoinedWritesApartAtOnce: replies read at once each see their own
// writes, their calls and their ends.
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

// joinedScan is toolScan.add and holdWriter.see as they were: each write
// copied whole after the tail into one buffer, and read there.
func joinedScan(writes [][]byte) (saw, cut, ended, hEnded bool) {
	var tail, htail []byte
	for _, p := range writes {
		if !(saw && cut) {
			b := append(append([]byte(nil), tail...), p...)
			says := scanReply(b)
			saw = saw || says&saysTool != 0
			if !cut && says&saysCut != 0 {
				cut, ended = true, true
			}
			if !ended {
				ended = says&saysEnd != 0 || bodyHas(b, "data: [DONE]") || bodyHas(b, "data:[DONE]") ||
					bodyHas(b, "event: message_stop") || bodyHas(b, "event:message_stop")
			}
			tail = append([]byte(nil), b[len(b)-min(len(b), toolScanTail):]...)
		}
		if !hEnded {
			var b []byte
			if len(htail) == 0 {
				b = append(b, '\n')
			}
			b = append(append(b, htail...), p...)
			if streamEnded(b) {
				hEnded = true
			} else {
				htail = append([]byte(nil), b[len(b)-min(len(b), holdTail):]...)
			}
		}
	}
	return
}

// TestScanInPlaceSeesAsJoined: streams of every wire format's calls, cuts
// and ends, among text long and short, written in pieces of any size and
// cut anywhere, are seen by toolScan and holdWriter as when each write was
// copied whole after the tail and read joined.
func TestScanInPlaceSeesAsJoined(t *testing.T) {
	events := []string{
		joinPoolPrefix,
		"data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"short\"}}\n\n",
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"content_block\":{\"type\": \"tool_use\",\"id\":\"toolu_1\"}}\n\n",
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"id\":\"c\"}]},\"finish_reason\":null}]}\n\n",
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\": \"length\"}]}\n\n",
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n",
		"data: [DONE]\n\n", "data:[DONE]\n\n",
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		"data: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"function_call\"}}\n\n",
		"data: {\"type\": \"response.completed\"}\n\n",
		"data: {\"type\":\"response.incomplete\"}\n\n",
		"data: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\"}}\n\n",
		"data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\" : {\"name\":\"f\"}}]},\"finishReason\":\"MAX_TOKENS\"}]}\n\n",
		"data: {\"error\":null,\"stop_reason\":\"max_tokens\"}\n\n",
		"data: {\"item\":{\"type\":\"tool_search_call\",\"execution\":\"client\"}}\n\n",
		"data: {\"delta\":{\"text\":\"says \\\"tool_use\\\" and \\\"type\\\":\\\"message_stop\\\" in text\"}}\n\n",
	}
	rng := rand.New(rand.NewPCG(11, 13))
	seen := map[[4]bool]int{}
	for range 3000 {
		var b strings.Builder
		for range rng.IntN(12) + 1 {
			e := events[rng.IntN(len(events))]
			if rng.IntN(3) == 0 {
				e = events[0] // mostly text, as a reply is
			}
			b.WriteString(e)
		}
		stream := b.String()
		var writes [][]byte
		for i := 0; i < len(stream); {
			n := []int{1, 30, 70, 900, 1000, 1100, 3000, 1 << 20}[rng.IntN(8)]
			n = min(rng.IntN(n)+1, len(stream)-i)
			writes = append(writes, []byte(stream[i:i+n]))
			i += n
		}
		saw, cut, ended, hEnded := joinedScan(writes)
		s, h := &toolScan{}, &holdWriter{}
		for _, w := range writes {
			s.add(w)
			h.see(w)
		}
		if s.saw != saw || s.cut != cut || s.ended != ended || h.ended != hEnded {
			t.Fatalf("%q in %d writes: saw %v cut %v ended %v, hold %v; joined %v %v %v, %v",
				stream, len(writes), s.saw, s.cut, s.ended, h.ended, saw, cut, ended, hEnded)
		}
		seen[[4]bool{saw, cut, ended, hEnded}]++
	}
	if len(seen) < 6 {
		t.Fatalf("only %d outcomes compared: %v", len(seen), seen)
	}
}
