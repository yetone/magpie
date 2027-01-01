package gateway

import (
	"encoding/json"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// wholeChatTail is chatTail.see as it read a chunk before its choices
// were read one at a time: the chunk decoded whole, encoding/json's way.
func wholeChatTail(t *chatTail, data []byte) {
	var v struct {
		Choices []chatTailChoice `json:"choices"`
		Usage   *cUsage          `json:"usage"`
	}
	if json.Unmarshal(data, &v) != nil {
		return
	}
	t.usage = v.Usage != nil && (v.Usage.PromptTokens > 0 || v.Usage.CompletionTokens > 0)
	for _, c := range v.Choices {
		d := c.Delta
		t.calls = t.calls || len(d.ToolCalls) > 0 || rawSays(d.FunctionCall) || len(c.Message.ToolCalls) > 0
		t.text = t.text || d.Content != "" || d.Refusal != "" || c.Message.Content != ""
		t.thought = t.thought || rawSays(d.ReasoningContent) || rawSays(d.Reasoning) || rawSays(d.ReasoningText) || len(d.ReasoningDetails) > 0
	}
}

// TestChatTailReadsChoicesAsWhole: chatTail.see reading a chunk's choices
// one at a time says of every chunk, a malformed one too, what decoding
// it whole said, and reads a chunk of text without allocating.
func TestChatTailReadsChoicesAsWhole(t *testing.T) {
	usage := `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2}}`
	chunks := []string{
		`{"id":"c","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning_content":"hm"}}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning":null,"reasoning_text":""}}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning_details":[{"type":"reasoning.text"}]}}]}`,
		`{"choices":[{"index":0,"delta":{"reasoning_text":"t"}}]}`,
		`{"choices":[{"index":0,"delta":{"content":"hi"}}]}`,
		`{"choices":[{"index":0,"delta":{"refusal":"no"}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"x","function":{"name":"Read"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"function_call":{"name":"Read"}}}]}`,
		`{"choices":[{"index":0,"delta":{"function_call":null}}]}`,
		`{"choices":[{"index":0,"message":{"role":"assistant","content":"whole"}}]}`,
		`{"choices":[{"index":0,"message":{"tool_calls":[{"id":"y"}]}}]}`,
		`{"choices":[{"index":0,"delta":{}},{"index":1,"delta":{"content":"second"}}]}`,
		`{"choices":[null]}`,
		`{"choices":null,"usage":{"prompt_tokens":1}}`,
		`{"usage":{"completion_tokens":4}}`,
		usage,
		`{"choices":{"delta":{"content":"x"}},"usage":{"prompt_tokens":9}}`,
		`{"choices":{},"usage":{"prompt_tokens":9}}`,
		`{"choices":"none","usage":{"prompt_tokens":9}}`,
		`{"choices":7,"usage":{"prompt_tokens":9}}`,
		`{"choices":["x"],"usage":{"prompt_tokens":9}}`,
		`{"choices":[{"delta":{"content":5}}],"usage":{"prompt_tokens":9}}`,
		`{"choices":[{"delta":{"content":"a"}},{"delta":{"tool_calls":7}}],"usage":{"prompt_tokens":9}}`,
		`{"choices":[{"delta":{"content":"a"}}],"usage":{"prompt_tokens":"9"}}`,
		`{"choices": [ {"delta" : {"content":"é"}} ] , "usage":{"prompt_tokens":0,"completion_tokens":0}}`,
		`[DONE]`,
		``,
	}
	// each chunk after each other one, from a fresh tail and from one
	// that has seen everything
	for _, a := range chunks {
		for _, b := range chunks {
			var got, want chatTail
			for _, c := range []string{a, b} {
				got.see([]byte(c))
				wholeChatTail(&want, []byte(c))
				if got.usage != want.usage || got.calls != want.calls || got.text != want.text || got.thought != want.thought {
					t.Fatalf("%s then %s: read %+v, whole %+v", a, b, got, want)
				}
			}
		}
	}
	var seen chatTail
	for _, c := range chunks {
		seen.see([]byte(c))
	}
	if !seen.text || !seen.calls || !seen.thought || seen.chunk.Choices != nil || seen.choice.Delta.Content != "" {
		t.Fatalf("after every chunk: %+v", seen)
	}

	if raceOn {
		return
	}
	var tail chatTail
	for _, c := range []string{chunks[5], chunks[1], `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"gpt-x","choices":[{"index":0,"delta":{"content":"word "},"finish_reason":null}]}`} {
		b := []byte(c)
		if n := testenv.AllocsPerRun(50, func() { tail.see(b) }); n != 0 {
			t.Errorf("%s: %.0f allocations, want none", c, n)
		}
	}
}
