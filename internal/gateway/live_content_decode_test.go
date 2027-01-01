package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// liveContentUnmarshalled is liveContentOf as it was, every event decoded
// by json.Unmarshal.
func liveContentUnmarshalled(proto provider.Protocol, b []byte) int {
	if len(b) == 0 || b[0] != '{' {
		return 0
	}
	strLen := func(raw json.RawMessage) int {
		if len(raw) == 0 {
			return 0
		}
		switch raw[0] {
		case '"':
			var s string
			if json.Unmarshal(raw, &s) == nil {
				return len(s)
			}
		case '[':
			var parts []struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(raw, &parts) == nil {
				n := 0
				for _, p := range parts {
					n += len(p.Text)
				}
				return n
			}
		}
		return 0
	}
	switch proto {
	case provider.Chat:
		var v struct {
			Choices []struct {
				Delta liveChatDelta `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal(b, &v) != nil {
			return 0
		}
		n := 0
		for _, ch := range v.Choices {
			d := ch.Delta
			n += len(d.ReasoningContent) + len(d.Reasoning) + len(d.ReasoningText) + strLen(d.Content)
			for _, tc := range d.ToolCalls {
				n += len(tc.Function.Name) + len(tc.Function.Arguments)
			}
		}
		return n
	case provider.Responses:
		var v struct {
			Type  string          `json:"type"`
			Delta json.RawMessage `json:"delta"`
			Item  struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"item"`
		}
		if json.Unmarshal(b, &v) != nil {
			return 0
		}
		if strings.HasSuffix(v.Type, ".delta") {
			return strLen(v.Delta)
		}
		if v.Type == "response.output_item.added" && v.Item.Type == "function_call" {
			return len(v.Item.Name)
		}
		return 0
	case provider.Gemini:
		var v struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text         string `json:"text"`
						FunctionCall struct {
							Name string          `json:"name"`
							Args json.RawMessage `json:"args"`
						} `json:"functionCall"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if json.Unmarshal(b, &v) != nil {
			return 0
		}
		n := 0
		for _, c := range v.Candidates {
			for _, p := range c.Content.Parts {
				n += len(p.Text)
				if p.FunctionCall.Name != "" || len(p.FunctionCall.Args) > 0 {
					n += len(p.FunctionCall.Name) + len(p.FunctionCall.Args)
				}
			}
		}
		return n
	default:
		var v struct {
			Type  string `json:"type"`
			Delta struct {
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			ContentBlock struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"content_block"`
		}
		if json.Unmarshal(b, &v) != nil {
			return 0
		}
		n := len(v.Delta.Text) + len(v.Delta.Thinking) + len(v.Delta.PartialJSON)
		if v.ContentBlock.Type == "tool_use" {
			n += len(v.ContentBlock.Name)
		}
		return n
	}
}

// TestLiveContentAsUnmarshalled: each protocol's events count what they
// counted decoded by json.Unmarshal: escapes, invalid UTF-8, keys in
// another case or given twice, values of the wrong type, and broken JSON.
func TestLiveContentAsUnmarshalled(t *testing.T) {
	texts := []string{`"word and more "`, `"line\nnext \"q\" \\ é 🙂"`, "\"中文 bad \xff\"", `"\ud800 lone"`, `""`, `null`, `1`, `{"a":1}`, `["x"]`}
	var cases [][2]any
	add := func(p provider.Protocol, s string) { cases = append(cases, [2]any{p, s}) }
	for _, x := range texts {
		add(provider.Chat, `{"choices":[{"delta":{"content":`+x+`},"finish_reason":null,"index":0}],"created":1,"id":"c","model":"m","object":"chat.completion.chunk","usage":null}`)
		add(provider.Chat, `{"choices":[{"delta":{"reasoning_content":`+x+`,"reasoning":`+x+`,"reasoning_text":`+x+`}}]}`)
		add(provider.Chat, `{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":`+x+`},"index":0},{"function":{"name":`+x+`}}]}}]}`)
		add(provider.Chat, `{"choices":[{"delta":{"content":[{"type":"text","text":`+x+`},{"text":"ab"}]}}]}`)
		add(provider.Chat, `{"Choices":[{"Delta":{"Content":`+x+`,"content":"zz"}}],"choices":[{"delta":{"CONTENT":`+x+`}}]}`)
		add(provider.Responses, `{"type":"response.output_text.delta","delta":`+x+`}`)
		add(provider.Responses, `{"type":"response.output_item.added","item":{"type":"function_call","name":`+x+`}}`)
		add(provider.Responses, `{"TYPE":"response.reasoning.delta","Delta":`+x+`}`)
		add(provider.Responses, `{"type":`+x+`,"delta":"abc"}`)
		add(provider.Responses, `{"delta":"abcd","type":"x.delta","delta":`+x+`}`)
		add(provider.Responses, `{"type":"response.output_text.delta","type":`+x+`,"delta":"abcde"}`)
		add(provider.Responses, `{"type":"response.output_item.added","item":{"type":`+x+`,"name":"nm"}}`)
		add(provider.Responses, `{"type":"response.output_item.added","item":{"type":"function_call","name":"nm"},"item":{"name":`+x+`}}`)
		add(provider.Responses, `{"type":"response.output_item.added","item":{"type":"function_call","name":"nm"},"item":`+x+`}`)
		add(provider.Responses, `{"type":"response.output_item.added","Item":{"Type":"function_call","NAME":"nm","type":`+x+`}}`)
		add(provider.Responses, `{"type":"response.output_text.delta","delta":"abc","item":{"name":`+x+`}}`)
		add(provider.Gemini, `{"candidates":[{"content":{"parts":[{"text":`+x+`},{"functionCall":{"name":`+x+`,"args":{"a": [1, 2]}}}]}}]}`)
		add(provider.Anthropic, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+x+`}}`)
		add(provider.Anthropic, `{"type":"content_block_delta","delta":{"thinking":`+x+`,"partial_json":`+x+`,"Text":"q"}}`)
		add(provider.Anthropic, `{"type":"content_block_start","content_block":{"type":"tool_use","name":`+x+`,"Name":"x"}}`)
	}
	for _, s := range []string{`{}`, `{"choices":null}`, `{"choices":[null]}`, `{"choices":{}}`, `{"choices":[{"delta":"x"}]}`,
		`{"choices":[{"delta":{"content":"a"}}]`, `{"choices":[{"delta":{"content":"a"}}]} x`, `{"choices":[{"delta":{"content":"a",}}]}`,
		`{"choices":[{"delta":{"content":"a"}}],"choices":[{"delta":{"content":"bbb"}}]}`,
		`null`, `[]`, `"x"`, ` {"type":"response.output_text.delta","delta":"lead"} `, `{"type":"response.output_text.delta","delta":"a","delta":"bb"} x`,
		`{"type":"response.output_text.\u0064elta","delta":"esc"}`, `{"type":"response.output_item.add\u0065d","item":{"type":"function\u005fcall","name":"n\u00e9"}}`,
		`{"\u0074ype":"response.output_text.delta","DELTA":"keyesc"}`, `{"type":"response.output_text.delta","delta":["x"]}`,
		`{"type":"response.output_text.delta","delta":[{"text":"part"}]}`, `{"type":"a.delta"}`, `{"type":"response.output_item.added"}`} {
		for _, p := range []provider.Protocol{provider.Chat, provider.Responses, provider.Gemini, provider.Anthropic} {
			add(p, s)
		}
	}
	counted := 0
	for _, c := range cases {
		p, s := c[0].(provider.Protocol), c[1].(string)
		got, want := liveContentOf(p, []byte(s)), liveContentUnmarshalled(p, []byte(s))
		if got != want {
			t.Errorf("%v %s: %d, unmarshalled %d", p, s, got, want)
		}
		if want > 0 {
			counted++
		}
	}
	if counted < 50 {
		t.Fatalf("only %d of %d cases count anything", counted, len(cases))
	}
}

// TestLiveContentAllocations: a plain text event, as nearly every event
// of a stream is, is counted with the decoded struct its one allocation
// (and a Chat chunk's choices), where json.Unmarshal took 6 to 16. An
// Anthropic or Responses event is read in place with none.
func TestLiveContentAllocations(t *testing.T) {
	for _, c := range []struct {
		p    provider.Protocol
		ev   string
		most float64
	}{
		{provider.Chat, `{"choices":[{"delta":{"content":"word and more "},"finish_reason":null,"index":0}],"created":1765700000,"id":"chatcmpl-msg_1","model":"m1","object":"chat.completion.chunk","usage":null}`, 2},
		{provider.Anthropic, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"word and more "}}`, 0},
		{provider.Anthropic, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"word\tand \"more"}}`, 0},
		{provider.Responses, `{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"word and more "}`, 0},
	} {
		b := []byte(c.ev)
		if liveContentOf(c.p, b) != len("word and more ") && liveContentOf(c.p, b) != len("word\tand \"more") {
			t.Fatalf("%v: counted %d", c.p, liveContentOf(c.p, b))
		}
		if n := testenv.AllocsPerRun(100, func() { liveContentOf(c.p, b) }); n > c.most && !raceOn {
			t.Errorf("%v: %.0f allocations, want at most %.0f", c.p, n, c.most)
		}
	}
}
