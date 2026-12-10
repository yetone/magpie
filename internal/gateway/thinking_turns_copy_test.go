package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// toolTurnsBody is a Claude Code turn of n tool calls, none with
// thinking, with text that json.Marshal escapes (<, >, &, U+2028) and
// space between tokens.
func toolTurnsBody(n, text int) []byte {
	word := strings.Repeat("if a < b && c > d { return x }  ", text/32+1)[:text]
	var b strings.Builder
	b.WriteString(`{ "model": "deepseek-v4-flash", "max_tokens": 1, "stream": true, "system": [{"type":"text","text":` + quoteJSON(word) + `}], "messages": [`)
	b.WriteString(`{"role":"user","content":[{"type":"text","text":"start"}]}`)
	for i := range n {
		fmt.Fprintf(&b, `, {"role": "assistant", "content": [ {"type":"text","text":%s}, {"type":"tool_use","id":"toolu_%04d","name":"Read","input":{"file_path":"/src/f%d.go"}} ]}`, quoteJSON(word[:text/4]), i, i)
		fmt.Fprintf(&b, `, {"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%04d","content":%s}]}`, i, quoteJSON(word))
	}
	b.WriteString(`, {"role":"assistant","content":[{"type":"redacted_thinking","data":"sealed"},{"type":"text","text":"done"}]}`)
	b.WriteString(`, {"role":"user","content":"go on"}]}`)
	return []byte(b.String())
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Every tool turn gets its thinking block, and the request is written
// once: a Claude Code turn of a few hundred KB was copied whole four
// times over and written twice by encoding/json, on each try.
func TestThinkingOnToolTurnsWritesOnce(t *testing.T) {
	body := toolTurnsBody(120, 1600)
	out := withThinkingOnToolTurns(body)
	var q struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(out, &q); err != nil {
		t.Fatal(err)
	}
	turns := 0
	for _, m := range q.Messages {
		if m.Role == "assistant" {
			turns++
			var c []struct {
				Type     string `json:"type"`
				Thinking string `json:"thinking"`
			}
			if err := json.Unmarshal(m.Content, &c); err != nil || len(c) == 0 || c[0].Type != "thinking" || c[0].Thinking != noReasoning {
				t.Fatalf("assistant turn %d without its thinking: %+v", turns, c)
			}
		}
	}
	if turns != 121 {
		t.Fatalf("%d assistant turns, want 121", turns)
	}
	allocs := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			withThinkingOnToolTurns(body)
		}
	})
	per := allocs.AllocedBytesPerOp()
	t.Logf("body %d B: %d B allocated a call", len(body), per)
	if per > int64(len(body))*3 {
		t.Errorf("%d B allocated for a %d B body: copied more than it writes", per, len(body))
	}
}
