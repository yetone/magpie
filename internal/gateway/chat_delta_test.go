package gateway

import (
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// chatDeltaChunks are Chat Completions chunks as relays send them, and
// as they could: text, reasoning under each name, strings with escapes,
// odd bytes and runes, and the chunks that aren't a piece of text.
var chatDeltaChunks = []string{
	`{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1765850000,"model":"gpt-5.5","system_fingerprint":"fp_1","choices":[{"index":0,"delta":{"content":"the quick brown fox "},"logprobs":null,"finish_reason":null}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"deepseek-v4","choices":[{"index":0,"delta":{"role":"assistant","content":null,"reasoning_content":"Let me think it over."},"finish_reason":null}],"usage":null}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"reasoning":"via openrouter"},"finish_reason":null}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"reasoning_text":"via copilot"}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"中文，好。😀"},"finish_reason":null}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"a\nb \"q\" \\ \/ TAB\t"}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"esc\u00e9 \ud83d\ude00 lone \ud800 end"}}]}`,
	"{\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"bad \xff\xfe utf8\"}}]}",
	"{\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"cut \xc3\"}}]}",
	"{\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"raw\tcontrol\"}}]}",
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"<think>"}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"</think>\n\nok"}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"","reasoning_content":""}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"Read","arguments":""}}]}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\": \"/a\"}"}}]}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":30,"total_tokens":42}}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"x"},"finish_reason":"length"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"thought","extra_content":{"google":{"thought":true}}}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":[{"type":"thinking","thinking":"mistral"},{"type":"text","text":"parts"}]}}]}`,
	`{"id":"c","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"zero"}},{"index":1,"delta":{"content":"one"}}]}`,
	`{"error":{"message":"Overloaded","type":"overloaded_error"}}`,
	`{"error":"quota exhausted"}`,
	`{"magpie_search":{"query":"go","hits":[{"url":"https://go.dev","title":"Go"}]}}`,
	`[DONE]`,
	`: keep-alive`,
}

// chatDeltaVariants are the chunks above with what a reader in place
// could get wrong: keys in other cases, escaped or folding to a field's
// name, members given twice, values of another kind, the struct's other
// fields, and space.
func chatDeltaVariants() []string {
	out := append([]string(nil), chatDeltaChunks...)
	base := `{"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]}`
	swaps := [][2]string{
		{`"choices"`, `"Choices"`},
		{`"choices"`, `"CHOICES"`},
		{`"choices"`, `"\u0063hoices"`},
		{`"choices":[`, `"choices":[{"index":0,"delta":{"content":"first"}}],"choices":[`},
		{`"choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]`, `"choices":null`},
		{`"choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]`, `"choices":{}`},
		{`"choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]`, `"choices":[]`},
		{`"choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]`, `"choices":[null]`},
		{`"choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]`, `"choices":[5]`},
		{`"choices":[{"index":0,"delta":{"content":"hello there"},"finish_reason":null}]`, `"other":1`},
		{`"model":"m"`, `"model":5`},
		{`"model":"m"`, `"model":"m","model":"n"`},
		{`"id":"c"`, `"id":7`},
		{`"id":"c"`, `"ID":"c"`},
		{`"model":"m"`, `"model":"m","usage":null`},
		{`"model":"m"`, `"model":"m","usage":{"prompt_tokens":3}`},
		{`"model":"m"`, `"model":"m","usage":{}`},
		{`"model":"m"`, `"model":"m","usage":5`},
		{`"model":"m"`, `"model":"m","Usage":{"completion_tokens":3}`},
		{`"model":"m"`, `"model":"m","error":null`},
		{`"model":"m"`, `"model":"m","error":{"message":"e"}`},
		{`"model":"m"`, `"model":"m","error":"e"`},
		{`"model":"m"`, `"model":"m","magpie_search":null`},
		{`"model":"m"`, `"model":"m","magpie_search":{"query":"q"}`},
		{`"model":"m"`, `"model":"m","magpie_Search":{"query":"q"}`},
		{`"model":"m"`, `"model":"m","extra":{"a":[1,2,{"b":null}]},"more":"x"`},
		{`"model":"m"`, `"model":"m","ſtuff":1`},
		{`"index":0`, `"index":"0"`},
		{`"index":0`, `"index":1`},
		{`"index":0`, `"index":12`},
		{`"index":0`, `"index":1.5`},
		{`"index":0`, `"index":-1`},
		{`"index":0`, `"index":1e2`},
		{`"index":0`, `"index":99999999999999999999`},
		{`"index":0`, `"index":null`},
		{`"index":0`, `"index":true`},
		{`"index":0`, `"index":0,"index":3`},
		{`"index":0`, `"Index":3`},
		{`"index":0,`, ``},
		{`"index":0`, `"index":0,"logprobs":null`},
		{`"index":0`, `"index":0,"logprobs":{"content":[]}`},
		{`"index":0`, `"index":0,"Delta":{"content":"x"}`},
		{`"finish_reason":null`, `"finish_reason":"stop"`},
		{`"finish_reason":null`, `"finish_reason":""`},
		{`"finish_reason":null`, `"finish_reason":5`},
		{`"finish_reason":null`, `"finish_reason":null,"finish_reason":"stop"`},
		{`"finish_reason":null`, `"Finish_reason":"stop"`},
		{`,"finish_reason":null`, ``},
		{`"delta":{`, `"Delta":{`},
		{`"delta":{`, `"delta":{"content":"first"},"delta":{`},
		{`"delta":{`, `"delta":{"reasoning_content":"merged"},"delta":{`},
		{`"delta":{"content":"hello there"}`, `"delta":null`},
		{`"delta":{"content":"hello there"}`, `"delta":[]`},
		{`"delta":{"content":"hello there"}`, `"delta":"x"`},
		{`"delta":{"content":"hello there"}`, `"delta":{}`},
		{`"content":"hello there"`, `"content":"hello there","content":"again"`},
		{`"content":"hello there"`, `"Content":"hello there"`},
		{`"content":"hello there"`, `"\u0063ontent":"hello there"`},
		{`"content":"hello there"`, `"content":null`},
		{`"content":"hello there"`, `"content":5`},
		{`"content":"hello there"`, `"content":{"a":1}`},
		{`"content":"hello there"`, `"content":[]`},
		{`"content":"hello there"`, `"content":[{"type":"text","text":"typed"}]`},
		{`"content":"hello there"`, ``},
		{`"content":"hello there"`, `"role":"assistant","content":"hello there"`},
		{`"content":"hello there"`, `"content":"hello there","refusal":null`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_content":"why"`},
		{`"content":"hello there"`, `"content":"hello there","reasoning":"why","reasoning_content":"because"`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_text":"why","reasoning":""`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_content":null`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_content":5`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_content":"a","reasoning_content":"b"`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_content":"a","reasoning_content":null`},
		{`"content":"hello there"`, `"content":"hello there","reasoning_text":"a","reasoning_text":null`},
		{`"content":"hello there"`, `"content":"hello there","Reasoning_content":"why"`},
		{`"content":"hello there"`, `"content":"hello there","reasoning":"wh\u0079"`},
		{`"content":"hello there"`, `"content":"hello there","tool_calls":null`},
		{`"content":"hello there"`, `"content":"hello there","tool_calls":[]`},
		{`"content":"hello there"`, `"content":"hello there","tool_calls":[{"index":0,"id":"c1","function":{"name":"Bash","arguments":"{}"}}]`},
		{`"content":"hello there"`, `"content":"hello there","Tool_calls":[{"index":0,"id":"c1","function":{"name":"Bash"}}]`},
		{`"content":"hello there"`, `"content":"hello there","extra_content":null`},
		{`"content":"hello there"`, `"content":"hello there","extra_content":{"google":{"thought":true}}`},
		{`"content":"hello there"`, `"content":"hello there","extra_content":{"google":{"thought":false}}`},
		{`"content":"hello there"`, `"content":"hello there","function_call":null`},
		{`"content":"hello there"`, `"content":"hello there","other":[{"x":"y"}]`},
		{`"hello there"`, `"hello \u0074here"`},
		{`"hello there"`, `"hello` + "\x7f" + `there"`},
		{`"hello there"`, `"<think>hello"`},
		{`"hello there"`, `""`},
		{`]}`, `] }`},
		{`{"id"`, ` { "id"`},
		{`"index":0,`, `"index" : 0 ,`},
		{`]}`, `]},`},
		{`]}`, `]`},
	}
	for _, s := range swaps {
		if !strings.Contains(base, s[0]) {
			panic(s[0])
		}
		out = append(out, strings.Replace(base, s[0], s[1], 1))
	}
	return out
}

func chatDecodes(d *chatDecoder, data string, decode func(*chatDecoder, string, func(Event)) error) ([]Event, error) {
	var evs []Event
	err := decode(d, data, func(e Event) { evs = append(evs, e) })
	return evs, err
}

// TestChatDeltaInPlaceAsDecoded: what chatDecoder.decode gives for a
// chunk, and leaves of its state, is what decoding the chunk whole does,
// for every chunk and variant, from a reply begun in each state the text
// reader has; and the chunks a reply is made of are read in place.
func TestChatDeltaInPlaceAsDecoded(t *testing.T) {
	starts := []chatDecoder{
		{started: true, tool: -1},
		{started: true, tool: -1, choice: "0"},
		{started: true, tool: -1, choice: "1"},
		{started: true, tool: -1, past: true},
		{started: true, tool: -1, lead: "<thi"},
		{started: true, tool: -1, thought: true, thoughtClose: "</think>"},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read"},
		{tool: 0},
	}
	inPlace := 0
	all := chatDeltaVariants()
	for _, data := range all {
		for i, s := range starts {
			fast, whole := s, s
			got, gotErr := chatDecodes(&fast, data, (*chatDecoder).decode)
			want, wantErr := chatDecodes(&whole, data, (*chatDecoder).decodeWhole)
			if !reflect.DeepEqual(got, want) || (gotErr == nil) != (wantErr == nil) {
				t.Errorf("start %d, %s:\n got %#v %v\nwant %#v %v", i, data, got, gotErr, want, wantErr)
			}
			if !reflect.DeepEqual(fast, whole) {
				t.Errorf("start %d, %s: left\n%#v\nwant\n%#v", i, data, fast, whole)
			}
		}
		if _, ok := chatDeltaInPlace(data); ok {
			inPlace++
		}
	}
	for _, i := range []int{0, 1, 2, 3, 4, 5, 6, 10, 11} {
		if _, ok := chatDeltaInPlace(chatDeltaChunks[i]); !ok {
			t.Errorf("not read in place: %s", chatDeltaChunks[i])
		}
	}
	if inPlace < 30 || inPlace > len(all)-50 {
		t.Fatalf("%d of %d read in place: the variants test little", inPlace, len(all))
	}
}

// TestChatDeltaAllocatesTheText: a chunk of text or reasoning with no
// escape is read with no allocation, its text the chunk's own bytes; one
// with escapes costs what unquoteJSON makes of it and nothing else.
func TestChatDeltaAllocatesTheText(t *testing.T) {
	for i, want := range []float64{0, 0, 0, 0, 0, 2, 2} {
		data := chatDeltaChunks[i]
		p, ok := chatDeltaInPlace(data)
		if !ok || p.text+p.think == "" {
			t.Fatalf("%s: not read in place", data)
		}
		if a := testenv.AllocsPerRun(100, func() { chatDeltaInPlace(data) }); a > want && !raceOn {
			t.Errorf("%s: %.0f allocations, want at most %.0f", data, a, want)
		}
	}
	// and decode passes it on with nothing of its own, once the reply's
	// text has begun
	var n int
	emit := func(e Event) { n += len(e.Text) }
	d := &chatDecoder{started: true, tool: -1, choice: "0", past: true}
	data := chatDeltaChunks[0]
	if a := testenv.AllocsPerRun(100, func() { d.decode(data, emit) }); a != 0 && !raceOn {
		t.Errorf("decode: %.0f allocations a chunk, want 0", a)
	}
}
