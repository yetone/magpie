package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// readToolTurnsBody is a Messages request of n tool turns: a user message of a
// tool result and a word, an assistant's of thinking, text and a call.
func readToolTurnsBody(n int) []byte {
	var sb strings.Builder
	sb.WriteString(`{"model":"claude-x","max_tokens":9,"stream":true,"system":[{"type":"text","text":"you are"}],"messages":[`)
	for i := range n {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%d","content":"%s"},{"type":"text","text":"go on"}]},`, i, strings.Repeat("out ", 40))
		fmt.Fprintf(&sb, `{"role":"assistant","content":[{"type":"thinking","thinking":"hmm","signature":"sig"},{"type":"text","text":"%s"},{"type":"tool_use","id":"toolu_%d","name":"Read","input":{"path":"/a/b"}}]}`, strings.Repeat("ok ", 30), i+1)
	}
	sb.WriteString(`]}`)
	return []byte(sb.String())
}

// TestReadAnthropicPartsMadeOnce: a message's Parts are made once, as many
// as its blocks, and a message whose blocks give none has nil Parts as
// before. Each message's blocks were a heap allocation of their own, its
// raw blocks another, and its Parts grew one append at a time: 3,107
// allocations for 60 tool turns read whole, 1,486 for their facts.
func TestReadAnthropicPartsMadeOnce(t *testing.T) {
	body := readToolTurnsBody(60)
	r, err := readAnthropicOpts(body, true, false, false, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Messages) != 120 {
		t.Fatalf("%d messages, want 120", len(r.Messages))
	}
	for i, m := range r.Messages {
		want := 2
		if m.Role == "assistant" {
			want = 3
		}
		if len(m.Parts) != want || cap(m.Parts) != want {
			t.Fatalf("message %d (%s): %d parts in room for %d, want %d", i, m.Role, len(m.Parts), cap(m.Parts), want)
		}
	}
	empty, err := readAnthropicOpts([]byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]},{"role":"assistant","content":[]},{"role":"user","content":[{"type":"unknown_kind"}]}]}`), true, false, false, true, true)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range empty.Messages[1:] {
		if m.Parts != nil {
			t.Errorf("message %d: Parts %#v, want nil", i+1, m.Parts)
		}
	}
	if raceOn {
		return
	}
	for _, c := range []struct {
		facts bool
		max   float64
	}{{false, 2800}, {true, 1400}} {
		n := testenv.AllocsPerRun(20, func() {
			if _, err := readAnthropicOpts(body, true, c.facts, false, true, true); err != nil {
				t.Fatal(err)
			}
		})
		if n > c.max {
			t.Errorf("facts=%v: %.0f allocations reading 60 tool turns, want at most %.0f", c.facts, n, c.max)
		}
	}
}
