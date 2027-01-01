package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// TestLiveChatInPlaceAsUnmarshalled: a Chat chunk counts what
// json.Unmarshal into the struct counted, over keys in other case, folded
// from other runes or escaped, members given twice, nulls, values of each
// wrong kind, and escaped, invalid or lone-surrogate text; what the
// in-place read takes itself, it counts the same, and it takes every
// chunk written the plain way.
func TestLiveChatInPlaceAsUnmarshalled(t *testing.T) {
	texts := []string{`"word "`, `"a\nb \"q\" é 🙂"`, "\"bad \xff\"", `"\ud800 x"`, `""`, `null`, `1`, `true`, `{}`, `["x"]`,
		`[{"type":"text","text":"part"},{"text":"two"}]`}
	keys := map[string][]string{
		"choices":           {`"choices"`, `"CHOICES"`, `"choice\u0073"`, `"choiceſ"`, `"choices "`},
		"delta":             {`"delta"`, `"Delta"`, `"d\u0065lta"`},
		"content":           {`"content"`, `"CONTENT"`, `"contents"`},
		"reasoning_content": {`"reasoning_content"`, `"reaſoning_content"`, `"reasoning_conten\u0074"`},
		"reasoning":         {`"reasoning"`, `"REASONING"`},
		"reasoning_text":    {`"reasoning_text"`, `"reasoning_te\u0078t"`},
		"tool_calls":        {`"tool_calls"`, `"Tool_Calls"`, `"tool_callſ"`},
		"function":          {`"function"`, `"FUNCTION"`, `"functio\u006e"`},
		"name":              {`"name"`, `"NAME"`, `"nam\u0065"`},
		"arguments":         {`"arguments"`, `"ARGUMENTS"`, `"argumentſ"`},
	}
	var evs []string
	for _, x := range texts {
		for _, ck := range keys["choices"] {
			for _, dk := range keys["delta"] {
				for _, field := range []string{"content", "reasoning_content", "reasoning", "reasoning_text"} {
					for _, fk := range keys[field] {
						evs = append(evs, `{"id":"c1","object":"chat.completion.chunk",`+ck+`:[{"index":0,`+dk+`:{`+fk+`:`+x+`,"role":"assistant"},"finish_reason":null}]}`)
					}
				}
				evs = append(evs, `{`+ck+`:[{`+dk+`:`+x+`}]}`, `{`+ck+`:[`+x+`]}`, `{`+ck+`:`+x+`}`)
			}
		}
		for _, tk := range keys["tool_calls"] {
			for _, fk := range keys["function"] {
				for _, nk := range keys["name"] {
					for _, ak := range keys["arguments"] {
						evs = append(evs, `{"choices":[{"delta":{`+tk+`:[{"index":0,"id":"call_1","type":"function",`+fk+`:{`+nk+`:`+x+`,`+ak+`:"{\"a\":1}"}}]}}]}`)
					}
				}
				evs = append(evs, `{"choices":[{"delta":{`+tk+`:[{`+fk+`:`+x+`}]}}]}`, `{"choices":[{"delta":{`+tk+`:[`+x+`,null]}}]}`)
			}
			evs = append(evs, `{"choices":[{"delta":{`+tk+`:`+x+`}}]}`)
		}
		evs = append(evs,
			`{"choices":[{"delta":{"content":"aa"}}],"choices":[{"delta":{"reasoning":`+x+`}}]}`,
			`{"choices":[{"delta":{"content":"aa"}},{"delta":{"content":"b"}}],"choices":[{"delta":{"reasoning":`+x+`}}]}`,
			`{"choices":[{"delta":{"content":"aa"},"delta":{"reasoning":`+x+`}}]}`,
			`{"choices":[{"delta":{"content":"aa","content":`+x+`}}]}`,
			`{"choices":[{"delta":{"reasoning":"aa","reasoning":`+x+`}}]}`,
			`{"choices":[{"delta":{"content":"a","reasoning_content":"bb","reasoning":"ccc","reasoning_text":`+x+`,"tool_calls":[{"function":{"name":"dddd","arguments":"eeeee"}}]}}]}`,
			`{"choices":[{"delta":{"reasoning_text":"ccc","reasoning":`+x+`,"reasoning_content":"bb","content":"a"}}]}`,
			`{"choices":[{"delta":{"content":"aa","CONTENT":`+x+`}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"function":{"name":"n","name":`+x+`}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"function":{"name":"n"},"function":{"arguments":`+x+`}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"function":{"name":"n"}}],"tool_calls":[{"function":{"arguments":`+x+`}}]}}]}`,
		)
	}
	evs = append(evs, `null`, `"x"`, `[]`, `1`, `{}`, ` {"choices":[{"delta":{"content":"sp"}}]} `, `{"choices":[{"delta":{"content":"a"}}]`,
		`{"choices":[{"delta":{"content":"a"}}]} x`, `{"choices":[{"delta":{"content":"a",}}]}`, ``, `{"choices":[{"delta":{"content":"a\x"}}]}`,
		`{"choices":[]}`, `{"choices":[],"usage":{"prompt_tokens":3}}`)
	counted, inPlace := 0, 0
	for _, s := range evs {
		b := []byte(strings.TrimSpace(s))
		want := liveContentUnmarshalled(provider.Chat, b)
		if got := liveContentOf(provider.Chat, b); got != want {
			t.Errorf("%s: %d, unmarshalled %d", s, got, want)
		}
		if len(b) > 0 && b[0] == '{' && jsonCheck(b) {
			if n, ok := liveChatInPlace(b); ok {
				inPlace++
				if n != want {
					t.Errorf("%s: in place %d, unmarshalled %d", s, n, want)
				}
			}
		}
		if want > 0 {
			counted++
		}
	}
	if counted < len(evs)/4 || inPlace < len(evs)/8 {
		t.Fatalf("of %d events %d count anything, %d read in place: the cases test little", len(evs), counted, inPlace)
	}
	for _, s := range []string{
		`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"Hello"},"logprobs":null,"finish_reason":null}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{"reasoning_content":"think","content":null}}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"Read","arguments":""}}]}}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":3}}`,
		`{"id":"c1","choices":[],"usage":{"prompt_tokens":9}}`,
		`{"choices":[{"delta":{"content":"a","reasoning_content":"bb","reasoning":"ccc","reasoning_text":"x","tool_calls":[{"function":{"name":"dddd","arguments":"eeeee"}}]}}]}`,
	} {
		if _, ok := liveChatInPlace([]byte(s)); !ok {
			t.Errorf("%s: not read in place", s)
		}
	}
}

// TestLiveChatAllocatesNothing: a Chat chunk is counted with no
// allocation; decoded, its choices were a slice an event.
func TestLiveChatAllocatesNothing(t *testing.T) {
	ev := []byte(`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"Hello there, how are you today?"},"finish_reason":null}]}`)
	if n := liveContentOf(provider.Chat, ev); n != len("Hello there, how are you today?") {
		t.Fatalf("counted %d", n)
	}
	if n := testenv.AllocsPerRun(100, func() { liveContentOf(provider.Chat, ev) }); n != 0 && !raceOn {
		t.Fatalf("%.0f allocations a chunk, want 0", n)
	}
}
