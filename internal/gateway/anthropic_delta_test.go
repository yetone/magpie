package gateway

import (
	"reflect"
	"strings"
	"testing"
)

// anthropicDeltaEvents are events of an Anthropic stream as they come,
// and as they could: each kind of delta, the events that aren't one, and
// strings with escapes, odd bytes and runes.
var anthropicDeltaEvents = []string{
	`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"the quick brown fox "}}`,
	`{"type":"content_block_delta","index":12,"delta":{"type":"text_delta","text":"中文，好。😀"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"a\nb \"q\" \\ \/ TAB\t"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"esc\u00e9 \ud83d\ude00 lone \ud800 end"}}`,
	"{\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"bad \xff\xfe utf8\"}}",
	"{\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"cut \xc3\"}}",
	"{\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"raw\tcontrol\"}}",
	`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\": \"/a/b\""}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me think it over."}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"est","estimated_tokens":12}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"EqQBCkgIARABGAIiQL"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"citations_delta","citation":{"type":"char_location"}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_01","name":"Read","input":{}}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"message_start","message":{"id":"msg_01","type":"message","role":"assistant","model":"claude-opus-5-5","usage":{"input_tokens":12,"output_tokens":1}}}`,
	`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":20}}`,
	`{"type":"message_stop"}`,
	`{"type":"ping"}`,
	`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
}

// anthropicDeltaVariants are the events above with what a reader in
// place could get wrong: keys in other cases, escaped or folding to a
// field's name, members given twice, values of another kind, members of
// the struct's other fields, and space.
func anthropicDeltaVariants() []string {
	out := append([]string(nil), anthropicDeltaEvents...)
	base := `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello there"}}`
	swaps := [][2]string{
		{`"type":"content_block_delta"`, `"Type":"content_block_delta"`},
		{`"type":"content_block_delta"`, `"TYPE":"content_block_delta"`},
		{`"type":"content_block_delta"`, `"\u0074ype":"content_block_delta"`},
		{`"type":"content_block_delta"`, `"type":"content_block_delta","type":"content_block_delta"`},
		{`"type":"content_block_delta"`, `"type":"content_block_delta","type":"ping"`},
		{`"type":"content_block_delta"`, `"type":"content_block_delt\u0061"`},
		{`"type":"content_block_delta"`, `"type":null`},
		{`"type":"content_block_delta"`, `"type":7`},
		{`"type":"content_block_delta",`, ``},
		{`"index":0`, `"index":"0"`},
		{`"index":0`, `"index":1.5`},
		{`"index":0`, `"index":-1`},
		{`"index":0`, `"index":1e2`},
		{`"index":0`, `"index":99999999999999999999`},
		{`"index":0`, `"index":null`},
		{`"index":0`, `"index":0,"index":3`},
		{`"index":0`, `"Index":0`},
		{`"index":0,`, ``},
		{`"index":0`, `"index":0,"message":{"id":"m"}`},
		{`"index":0`, `"index":0,"usage":{"output_tokens":"x"}`},
		{`"index":0`, `"index":0,"message":5`},
		{`"index":0`, `"index":0,"content_block":"x"`},
		{`"index":0`, `"index":0,"error":[]`},
		{`"type":"content_block_delta"`, `"type":"content_block_delta","Type":"ping"`},
		{`"delta":{`, `"delta":{"type":"text_delta","text":"first"},"Delta":{"type":"thinking_delta"},"delta":{`},
		{`"text":"hello there"}`, `"text":"hello there"},"Delta":{"type":"thinking_delta"}`},
		{`"text":"hello there"}`, `"text":"hello there"},"delta":{"type":"text_delta"}`},
		{`"text":"hello there"`, `"text":"hello there","text":null`},
		{`"text":"hello there"`, `"text":"hello there","Text":"other"`},
		{`"type":"text_delta"`, `"type":"text_delta","Type":"thinking_delta"`},
		{`"index":0`, `"index":0,"usage":{"output_tokens":3}`},
		{`"index":0`, `"index":0,"error":{"type":"e"}`},
		{`"index":0`, `"index":0,"content_block":{"type":"tool_use"}`},
		{`"index":0`, `"index":0,"content_blocK":{"type":"tool_use"}`},
		{`"index":0`, `"index":0,"extra":{"a":[1,2,{"b":null}]},"more":"x"`},
		{`"index":0`, `"index":0,"Extra":1`},
		{`"delta":{`, `"Delta":{`},
		{`"delta":{`, `"delta":{"type":"text_delta","text":"first"},"delta":{`},
		{`"delta":{"type":"text_delta","text":"hello there"}`, `"delta":null`},
		{`"delta":{"type":"text_delta","text":"hello there"}`, `"delta":[]`},
		{`"delta":{"type":"text_delta","text":"hello there"}`, `"delta":"x"`},
		{`"text":"hello there"`, `"text":"hello there","text":"again"`},
		{`"text":"hello there"`, `"Text":"hello there"`},
		{`"text":"hello there"`, `"\u0074ext":"hello there"`},
		{`"text":"hello there"`, `"text":null`},
		{`"text":"hello there"`, `"text":5`},
		{`"text":"hello there"`, `"text":{"a":1}`},
		{`"text":"hello there"`, ``},
		{`"text":"hello there"`, `"text":"hello there","partial_json":5`},
		{`"text":"hello there"`, `"text":"hello there","partial_json":"x"`},
		{`"text":"hello there"`, `"text":"hello there","thinking":true`},
		{`"text":"hello there"`, `"text":"hello there","thinking":"t"`},
		{`"text":"hello there"`, `"text":"hello there","signature":"s"`},
		{`"text":"hello there"`, `"text":"hello there","estimated_tokens":3`},
		{`"text":"hello there"`, `"text":"hello there","ſignature":"s"`},
		{`"text":"hello there"`, `"text":"hello there","stop_reason":"end_turn"`},
		{`"text":"hello there"`, `"text":"hello there","stop_details":{}`},
		{`"text":"hello there"`, `"text":"hello there","safeguard_results":[]`},
		{`"text":"hello there"`, `"text":"hello there","stop_sequence":null`},
		{`"text":"hello there"`, `"text":"hello there","other":[{"x":"y"}]`},
		{`"type":"text_delta"`, `"type":"input_json_delta"`},
		{`"type":"text_delta"`, `"type":"thinking_delta"`},
		{`"type":"text_delta"`, `"type":"signature_delta"`},
		{`"type":"text_delta"`, `"type":"text_delt\u0061"`},
		{`"type":"text_delta"`, `"type":"text_delta","type":"thinking_delta"`},
		{`"type":"text_delta"`, `"Type":"text_delta"`},
		{`"type":"text_delta"`, `"type":null`},
		{`"type":"text_delta",`, ``},
		{`"hello there"`, `"hello \u0074here"`},
		{`"hello there"`, `"hello` + "\x7f" + `there"`},
		{`}}`, `} }`},
		{`{"type"`, ` { "type"`},
		{`"index":0,`, `"index" : 0 ,`},
		{`}}`, `}},`},
		{`}}`, `}`},
	}
	for _, s := range swaps {
		if !strings.Contains(base, s[0]) {
			panic(s[0])
		}
		out = append(out, strings.Replace(base, s[0], s[1], 1))
	}
	// the variants for the other kinds of delta too
	for _, kind := range []string{"input_json_delta", "thinking_delta"} {
		field := map[string]string{"input_json_delta": "partial_json", "thinking_delta": "thinking"}[kind]
		b := `{"type":"content_block_delta","index":2,"delta":{"type":"` + kind + `","` + field + `":"piece"}}`
		out = append(out, b,
			strings.Replace(b, `"`+field+`":"piece"`, `"`+field+`":"piece","`+field+`":"twice"`, 1),
			strings.Replace(b, `"`+field+`":"piece"`, `"`+field+`":7`, 1),
			strings.Replace(b, `"`+field+`":"piece"`, `"`+field+`":null`, 1),
			strings.Replace(b, `"`+field+`":"piece"`, `"text":"other"`, 1),
			strings.Replace(b, `"`+field+`":"piece"`, `"`+field+`":"piece","text":9`, 1))
	}
	return out
}

func anthropicEmits(data string, decode func(string, func(Event)) error) ([]Event, error) {
	var evs []Event
	err := decode(data, func(e Event) { evs = append(evs, e) })
	return evs, err
}

// TestAnthropicDeltaInPlaceAsDecoded: what decodeAnthropic gives for an
// event is what decoding it whole gives, for every event and variant,
// and the deltas a reply is made of are read in place.
func TestAnthropicDeltaInPlaceAsDecoded(t *testing.T) {
	inPlace := 0
	all := anthropicDeltaVariants()
	for _, data := range all {
		got, gotErr := anthropicEmits(data, decodeAnthropic)
		want, wantErr := anthropicEmits(data, decodeAnthropicDecoded)
		if !reflect.DeepEqual(got, want) || (gotErr == nil) != (wantErr == nil) {
			t.Errorf("%s:\n got %#v %v\nwant %#v %v", data, got, gotErr, want, wantErr)
		}
		if _, ok := anthropicDeltaInPlace(data); ok {
			inPlace++
		}
	}
	for _, i := range []int{0, 1, 2, 3, 7, 8, 9} {
		if _, ok := anthropicDeltaInPlace(anthropicDeltaEvents[i]); !ok {
			t.Errorf("not read in place: %s", anthropicDeltaEvents[i])
		}
	}
	if inPlace < 20 || inPlace > len(all)-40 {
		t.Fatalf("%d of %d read in place: the variants test little", inPlace, len(all))
	}
}

// TestAnthropicDeltaAllocatesTheText: a text delta with no escape costs
// nothing, its text the event's own bytes; one with escapes costs what
// unquoteJSON makes of it (its buffer, and a copy when \u escapes left
// it much too big) and nothing else.
func TestAnthropicDeltaAllocatesTheText(t *testing.T) {
	var n int
	emit := func(e Event) { n += len(e.Text) }
	for i, want := range []float64{0, 0, 2, 2} {
		data := anthropicDeltaEvents[i]
		if a := testing.AllocsPerRun(100, func() { decodeAnthropic(data, emit) }); a != want && !raceOn {
			t.Errorf("%s: %.0f allocations a delta, want %.0f", data, a, want)
		}
	}
	for _, data := range []string{
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\": 1"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me think."}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"1, 2"}}`,
	} {
		ev, ok := anthropicDeltaInPlace(data)
		if !ok || ev.Text == "" {
			t.Fatalf("%s: not read in place", data)
		}
		if plain := !strings.Contains(data, `\`); plain {
			if a := testing.AllocsPerRun(100, func() { anthropicDeltaInPlace(data) }); a != 0 && !raceOn {
				t.Errorf("%s: %.0f allocations, want 0", data, a)
			}
		}
	}
}
