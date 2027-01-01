package gateway

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// toolScanSearched is toolScan as it was: each needle and each mark
// searched for apart, over a copy of the tail and the piece.
type toolScanSearched struct {
	tail            []byte
	saw, cut, ended bool
}

func (s *toolScanSearched) add(p []byte) {
	if len(p) == 0 || s.saw && s.cut {
		return
	}
	b := append(s.tail, p...)
	s.saw = s.saw || toolInSearched(b) || markedSearched(b, clientTool)
	if !s.cut {
		for _, m := range cutMarks {
			if markedSearched(b, m) {
				s.cut, s.ended = true, true
				break
			}
		}
		for _, m := range endMarks {
			if markedSearched(b, m) {
				s.ended = true
				break
			}
		}
		s.ended = s.ended || bodyHas(b, "data: [DONE]") || bodyHas(b, "data:[DONE]") ||
			bodyHas(b, "event: message_stop") || bodyHas(b, "event:message_stop")
	}
	keep := min(len(b), 64)
	s.tail = append(s.tail[:0:0], b[len(b)-keep:]...)
}

func markedSearched(b []byte, m replyMark) bool {
	for i := 0; ; {
		j := bodyIndexBytes(b[i:], m.key)
		if j < 0 {
			return false
		}
		i += j + len(m.key)
		rest := bytes.TrimLeft(b[i:], " \t\r\n")
		if len(rest) == 0 || rest[0] != ':' {
			continue
		}
		if bytes.HasPrefix(bytes.TrimLeft(rest[1:], " \t\r\n"), m.value) {
			return true
		}
	}
}

func toolInSearched(b []byte) bool {
	for _, v := range toolValues {
		for i := 0; ; {
			j := bodyIndexBytes(b[i:], v)
			if j < 0 {
				break
			}
			at := i + j
			if k := bytes.TrimRight(b[:at], " \t\r\n"); len(k) > 0 && k[len(k)-1] == ':' {
				return true
			}
			i = at + 1
		}
	}
	for i := 0; ; {
		j := bodyIndexBytes(b[i:], geminiCall)
		if j < 0 {
			return false
		}
		at := i + j + len(geminiCall)
		if k := bytes.TrimLeft(b[at:], " \t\r\n"); len(k) > 0 && k[0] == ':' {
			return true
		}
		i = at
	}
}

// replyScanStreams are replies in every wire format, each a tool call, a
// cut, an end or none, as their vendors send them.
var replyScanStreams = []string{
	"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":9}}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"set \\\"type\\\":\\\"tool_use\\\" and \\\"error\\\":{} here\"}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"Bash\",\"input\":{}}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":12}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
	"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"so\"}}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\": \"max_tokens\"},\"usage\":{\"output_tokens\":32000}}\n\n",
	"event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n",
	"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\",\"tool_calls\":[]},\"finish_reason\":null}]}\n\n" +
		"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\" : \"tool_calls\"}]}\n\ndata: [DONE]\n\n",
	"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"length\"}]}\n\ndata:[DONE]\n\n",
	"data: {\"error\":{\"message\":\"upstream overloaded\",\"type\":\"api_error\"}}\n\n",
	"event: response.output_item.added\ndata: {\"type\":\"response.output_item.added\",\"item\":{\"type\":\"function_call\",\"name\":\"shell\"}}\n\n" +
		"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\",\"error\":null,\"incomplete_details\":null}}\n\n",
	"data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"tool_search_call\",\"execution\":\"client\",\"call_id\":\"ts_1\"}}\n\n",
	"data: {\"type\":\"response.incomplete\",\"response\":{\"id\":\"resp_cut\",\"status\":\"incomplete\",\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n",
	"data: {\"type\": \"error\",\"code\":\"server_error\"}\n\n",
	"data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\" :\n {\"name\":\"ls\",\"args\":{}}}]}}]}\n\n" +
		"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"so\"}],\"role\":\"model\"},\"finishReason\": \"MAX_TOKENS\"}]}\n\n",
	"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"so\"}],\"role\":\"model\"},\"finishReason\":\"STOP\"}]}\n\n",
	`{"type":"message","content":[{"type":"text","text":"` + strings.Repeat("long words ", 300) + `"}],"stop_reason":"end_turn"}`,
	// a key that overlaps itself: searched for, the second is passed over
	`{"x":"type"type": "error"}`, `{"x":"stop_reason"stop_reason":"max_tokens"}`,
	`{"x":"execution"execution":"client"}`, `{"x":"functionCall"functionCall":{}}`,
	`{"x":"type"type"type":"response.completed"}`,
}

// replyScanBits are pieces a reply's bytes are made of, needles that
// overlap themselves ("type"type") and spaces around colons among them.
var replyScanBits = []string{
	`"type"`, `"type`, `type"`, `:`, ` `, "\n", "\t", `"error"`, `{`, `}`, `"tool_use"`, `"functionCall"`,
	`\"`, `"execution"`, `"client"`, `data: [DONE]`, `data:[DONE]`, `event: message_stop`, `"stop_reason"`,
	`"finish_reason"`, `"finishReason"`, `"`, `x`, `"length"`, `"MAX_TOKENS"`, `"response.failed"`,
	`"message_stop"`, `"response.completed"`, `"max_tokens"`, `"shell_call"`, `"local_shell_call"`, `,`, `null`,
}

// TestToolScanAsSearched: a reply read once at each quote is seen as each
// needle searched for apart saw it, in every wire format, cut at every
// step, and in replies of needles that overlap and run into each other.
func TestToolScanAsSearched(t *testing.T) {
	if replyNeedleCount > 32 {
		t.Fatalf("%d needles, scanReply keeps 32", replyNeedleCount)
	}
	streams := append([]string(nil), replyScanStreams...)
	rng := rand.New(rand.NewSource(1))
	for range 3000 {
		var sb strings.Builder
		for range 1 + rng.Intn(60) {
			sb.WriteString(replyScanBits[rng.Intn(len(replyScanBits))])
		}
		streams = append(streams, sb.String())
	}
	seen := map[[3]bool]int{}
	for si, stream := range streams {
		for _, step := range []int{1, 2, 7, 13, 64, 200, 1500, len(stream)} {
			var got toolScan
			var want toolScanSearched
			for i := 0; i < len(stream); i += step {
				p := []byte(stream[i:min(i+step, len(stream))])
				got.add(p)
				want.add(p)
				if got.saw != want.saw || got.cut != want.cut || got.ended != want.ended ||
					string(got.tail[:got.tailN]) != string(want.tail) {
					t.Fatalf("stream %d (%q) by %d, at %d: saw %v cut %v ended %v tail %q; searched %v %v %v %q",
						si, stream, step, i, got.saw, got.cut, got.ended, got.tail[:got.tailN],
						want.saw, want.cut, want.ended, want.tail)
				}
			}
			seen[[3]bool{got.saw, got.cut, got.ended}]++
		}
	}
	if len(seen) < 5 {
		t.Fatalf("only %d outcomes seen: %v", len(seen), seen)
	}
}

// TestToolScanAddAllocatesNothing: an event's piece is read with no
// allocation; tail and piece were copied to the heap on every write.
func TestToolScanAddAllocatesNothing(t *testing.T) {
	ev := []byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello there, how are you today?\"}}\n\n")
	var s toolScan
	if n := testenv.AllocsPerRun(100, func() { s.add(ev) }); n != 0 && !raceOn {
		t.Fatalf("%.0f allocations an event, want 0", n)
	}
	if s.saw || s.cut || s.ended {
		t.Fatalf("a text delta: saw %v cut %v ended %v", s.saw, s.cut, s.ended)
	}
}
