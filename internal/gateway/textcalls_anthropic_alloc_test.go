package gateway

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// plainAnthropicStream is a Messages reply of n text deltas and no call,
// as Claude Code is streamed one on a provider that speaks Messages.
func plainAnthropicStream(n int) []byte {
	var b strings.Builder
	b.WriteString("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"m\",\"content\":[],\"stop_reason\":null,\"usage\":{\"input_tokens\":4,\"output_tokens\":1}}}\n\n")
	b.WriteString("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
	b.WriteString("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Done <b>\\\"ok\\\"</b>\\n\"}}\n\n")
	for i := range n {
		fmt.Fprintf(&b, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"word%d \"}}\n\n", i)
	}
	b.WriteString("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
	b.WriteString("event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":60}}\n\n")
	b.WriteString("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	return []byte(b.String())
}

// relayPlain runs a stream through anthropicTextCalls in the chunks a
// reader hands on.
func relayPlain(stream []byte, chunk int) []byte {
	t := &anthropicTextCalls{names: map[string]bool{"Read": true, "Bash": true}, sse: true}
	var out []byte
	for at := 0; at < len(stream); at += chunk {
		out = append(out, t.write(stream[at:min(at+chunk, len(stream))])...)
	}
	return append(out, t.flush()...)
}

// TestAnthropicTextDeltaGoesAsItCame: a Messages reply that writes no call
// goes on byte for byte, each text delta as the vendor sent it, not
// decoded and encoded again. Every streamed reply to an agent with tools
// on a Messages provider is read this way, and each delta's new encoding
// was most of what the relay allocated per word (two maps, a JSON
// encoding and two copies of it).
func TestAnthropicTextDeltaGoesAsItCame(t *testing.T) {
	stream := plainAnthropicStream(60)
	for _, chunk := range []int{1, 7, 64, len(stream)} {
		if got := relayPlain(stream, chunk); !bytes.Equal(got, stream) {
			t.Fatalf("chunks of %d: the reply changed:\n%s", chunk, got)
		}
	}
	// a delta held for a mark's beginning ("<" of a call) still goes on as
	// text once it is no call, in its own new event
	held := bytes.Replace(stream, []byte(`"text":"word5 "`), []byte(`"text":"word5 <"`), 1)
	held = bytes.Replace(held, []byte(`"text":"word6 "`), []byte(`"text":"3 is less"`), 1)
	got := relayPlain(held, len(held))
	if !bytes.Contains(got, []byte(`"text":"word5 "`)) || !bytes.Contains(got, []byte(`"text":"<3 is less"`)) {
		t.Fatalf("a held '<' was lost:\n%s", got)
	}

	allocs := testenv.AllocsPerRun(20, func() { relayPlain(stream, 512) })
	t.Logf("a %d-byte reply of 61 deltas: %.0f allocations", len(stream), allocs)
	// 2,740 before: each delta's map decode and new encoding
	if allocs > 650 {
		t.Fatalf("a %d-byte reply of 61 deltas made %.0f allocations, want at most 650", len(stream), allocs)
	}
}
