package gateway

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// streamNeedles are what each event of a streamed reply is looked for,
// by mayCall, mayReason, mayRefuse, toolScan, upstreamOf, upstreamTier
// and mayStop.
var streamNeedles = []string{`"tool_calls"`, `"tool_use"`, `"function_call"`, "reasoning", "thinking", "encrypted_content", `"thought"`,
	`error`, `failed`, `refusal`, `filter`, `incomplete`, `finishReason`, `blockReason`, `"sensitive"`,
	"data: [DONE]", "data:[DONE]", "event: message_stop", "event:message_stop", `"provider"`, `"finalProvider"`,
	`"service_tier"`, `stop_reason"`, `"response.`, `finish_reason"`}

var streamEvents = [][]byte{
	[]byte("data: {\"id\":\"chatcmpl-msg_01XFDUDYJgAACzvnptvVoYEL\",\"object\":\"chat.completion.chunk\",\"created\":1765670000,\"model\":\"claude-opus-5-5\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"the quick brown fox jumps \"},\"finish_reason\":null}]}\n\n"),
	[]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"the quick brown fox jumps \"}}\n\n"),
	[]byte("data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"thinking it over\"},\"finish_reason\":null}],\"provider\":\"DeepInfra\",\"service_tier\":\"default\"}\n\n"),
	[]byte("data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"name\":\"Read\",\"arguments\":\"\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n"),
	[]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"refusal\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"),
	[]byte("event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"server_error\"}}}\n\n"),
	[]byte(`{"candidates":[{"content":{"parts":[{"text":"x","thought":true}]},"finishReason":"SAFETY"}],"promptFeedback":{"blockReason":"OTHER"}}`),
	[]byte("data: {\"choices\":[{\"delta\":{\"content\":\"error error failed filter refusal \\\"sensitive\\\" incomplete data: [DONE]\"}}]}\n\n"),
}

// TestSmallBodyIndexIsIndex holds bodyIndex to bytes.Index under 1 KB,
// where it stops at a needle's rarest byte: the needles each event of a
// reply is looked for, in events of each wire format and in text, cut at
// every length; and random bodies of a few bytes, where a needle stops
// often enough to go on by strings.Index.
func TestSmallBodyIndexIsIndex(t *testing.T) {
	found := 0
	for _, ev := range streamEvents {
		for end := 0; end <= len(ev); end++ {
			for _, from := range []int{0, 1, 7} {
				if from > end {
					continue
				}
				b := ev[from:end]
				for _, n := range streamNeedles {
					got, want := bodyIndex(b, n), bytes.Index(b, []byte(n))
					if got != want {
						t.Fatalf("bodyIndex(%q, %q) = %d, want %d", b, n, got, want)
					}
					if want >= 0 && end == len(ev) && from == 0 {
						found++
					}
				}
			}
		}
	}
	if found < 20 {
		t.Fatalf("only %d needles found: the events test little", found)
	}
	r := rand.New(rand.NewPCG(3, 4))
	alpha := []byte(` "eta:,{}vXQ\`)
	for range 20000 {
		b := make([]byte, r.IntN(1024))
		for i := range b {
			b[i] = alpha[r.IntN(len(alpha))]
		}
		var n string
		if len(b) > 9 && r.IntN(2) == 0 {
			at := r.IntN(len(b) - 8)
			n = string(b[at : at+2+r.IntN(6)])
		} else {
			nb := make([]byte, 2+r.IntN(5))
			for i := range nb {
				nb[i] = alpha[r.IntN(len(alpha))]
			}
			n = string(nb)
		}
		if got, want := bodyIndex(b, n), bytes.Index(b, []byte(n)); got != want {
			t.Fatalf("bodyIndex(%q) = %v, want %v in %q", n, got, want, b)
		}
	}
}

// TestSmallBodyIndexAllocatesNothing: looking for a needle in an event
// allocates nothing.
func TestSmallBodyIndexAllocatesNothing(t *testing.T) {
	ev := streamEvents[0]
	if n := testenv.AllocsPerRun(100, func() {
		for _, s := range streamNeedles {
			bodyIndex(ev, s)
		}
	}); n != 0 && !raceOn {
		t.Fatalf("%.0f allocations, want 0", n)
	}
}

// BenchmarkStreamEventNeedles: the needles every event of a reply is
// looked for, in a Chat chunk.
func BenchmarkStreamEventNeedles(b *testing.B) {
	ev := streamEvents[0]
	for b.Loop() {
		for _, s := range streamNeedles {
			bodyIndex(ev, s)
		}
	}
}
