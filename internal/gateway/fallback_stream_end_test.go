package gateway

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// holdSeenSearched is holdWriter.see as it was: each of streamEnds
// searched for apart, over a copy of the tail and the write.
type holdSeenSearched struct {
	tail  []byte
	ended bool
}

func (h *holdSeenSearched) see(b []byte) {
	if h.ended {
		return
	}
	buf := append(h.tail, b...)
	if len(h.tail) == 0 {
		buf = append([]byte{'\n'}, b...)
	}
	for _, m := range streamEnds {
		if bodyHasBytes(buf, m) {
			h.ended = true
			return
		}
	}
	h.tail = append(h.tail[:0], buf[max(len(buf)-32, 0):]...)
}

// streamEndBits are pieces a stream's bytes are made of: the markers'
// parts, the spaces SSE and JSON allow, and what comes near them.
var streamEndBits = []string{
	`"type":`, `"type": `, `"type"`, `:`, ` `, "\n", "\r\n", `"`, `"response.completed"`, `"response.incomplete"`,
	`"message_stop"`, `message_stop`, `[DONE]`, `data:`, `data: `, `event:`, `event: `, `"response.created"`,
	`{`, `}`, `x`, `\"`, `"message_start"`, `response.completed`, `"type":"`, "\ndata:", "\nevent:",
}

// TestHoldSeeAsSearched: a stream's end is seen, reading each quote and
// line once, at the write the ten searches saw it, with the same tail, in
// every protocol, cut at every step, from a handed-over reply's restart
// too.
func TestHoldSeeAsSearched(t *testing.T) {
	streams := []string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"say \\\"type\\\":\\\"message_stop\\\" and data: [DONE]\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		"event:message_stop\ndata:{\"type\": \"message_stop\"}\n\n",
		"data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n",
		"data:{\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata:[DONE]\n\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"x\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{}}\n\n",
		"data: {\"type\": \"response.incomplete\",\"response\":{}}\n\n",
		"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"so\"}]},\"finishReason\":\"STOP\"}]}\n\n",
		"[DONE]", "message_stop", `{"type":"message_stop"}`, "data: [DONE]",
		`{"type":"message","content":[{"type":"text","text":"` + strings.Repeat("long words ", 300) + `"}]}`,
	}
	rng := rand.New(rand.NewSource(1))
	for range 4000 {
		var sb strings.Builder
		for range 1 + rng.Intn(40) {
			sb.WriteString(streamEndBits[rng.Intn(len(streamEndBits))])
		}
		streams = append(streams, sb.String())
	}
	ends := 0
	for si, stream := range streams {
		for _, step := range []int{1, 2, 5, 13, 31, 64, 1500, len(stream)} {
			h := &holdWriter{}
			var want holdSeenSearched
			for i := 0; i < len(stream); i += step {
				p := []byte(stream[i:min(i+step, len(stream))])
				h.see(p)
				want.see(p)
				if h.ended != want.ended || !h.ended && string(h.tail[:h.tailN]) != string(want.tail) {
					t.Fatalf("stream %d (%q) by %d, at %d: ended %v tail %q; searched %v %q",
						si, stream, step, i, h.ended, h.tail[:h.tailN], want.ended, want.tail)
				}
				if i == len(stream)/2 && !h.ended && si%2 == 0 {
					h.tailN, want.tail = 0, nil // handed over: the next reply starts a line
				}
			}
			if h.ended {
				ends++
			}
		}
	}
	if ends < 1000 {
		t.Fatalf("only %d ends seen: the cases test little", ends)
	}
}

// TestHoldSeeAllocatesNothing: an event's write is read with no
// allocation; tail and write were copied to the heap on every write.
func TestHoldSeeAllocatesNothing(t *testing.T) {
	ev := []byte("data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello there, how are you today?\"}}]}\n\n")
	h := &holdWriter{}
	if n := testenv.AllocsPerRun(100, func() { h.see(ev) }); n != 0 && !raceOn {
		t.Fatalf("%.0f allocations a write, want 0", n)
	}
	if h.ended {
		t.Fatal("a content chunk ended the stream")
	}
}
