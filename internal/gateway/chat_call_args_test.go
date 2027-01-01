package gateway

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// madeCallID is an id magpie makes for a call that came with none, new
// each time it is made.
var madeCallID = regexp.MustCompile(`call_[0-9a-f]{24}__[A-Za-z0-9_-]+`)

// chatSame is a decoder's state as a test compares it, but for the ids
// it made.
func chatSame(state string) string {
	return madeCallID.ReplaceAllString(state, "call_MADE")
}

// sameMade is events as a test compares them, but for the ids made.
func sameMade(evs []Event) []Event {
	for i := range evs {
		evs[i].ID = madeCallID.ReplaceAllString(evs[i].ID, "call_MADE")
	}
	return evs
}

// chatCallVariants are a call's arguments chunk with what a reader in
// place could get wrong: the call's first chunk, an id or name again,
// two calls, Gemini's signature, indexes of every kind, keys that fold,
// members twice, values of another kind, text beside the call, and space.
func chatCallVariants() []string {
	base := `{"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"pa"}}]},"finish_reason":null}]}`
	out := []string{base}
	swaps := [][2]string{
		{`"index":0,"function"`, `"index":1,"function"`},
		{`"index":0,"function"`, `"index":7,"function"`},
		{`"index":0,"function"`, `"function"`},
		{`"index":0,"function"`, `"index":null,"function"`},
		{`"index":0,"function"`, `"index":-1,"function"`},
		{`"index":0,"function"`, `"index":1.0,"function"`},
		{`"index":0,"function"`, `"index":1e0,"function"`},
		{`"index":0,"function"`, `"index":"0","function"`},
		{`"index":0,"function"`, `"index":99999999999,"function"`},
		{`"index":0,"function"`, `"index":0,"index":1,"function"`},
		{`"index":0,"function"`, `"Index":1,"function"`},
		{`"index":0,"function"`, `"index":0,"id":"call_1","function"`},
		{`"index":0,"function"`, `"index":0,"id":"call_2","function"`},
		{`"index":0,"function"`, `"index":0,"id":"","function"`},
		{`"index":0,"function"`, `"index":0,"id":null,"function"`},
		{`"index":0,"function"`, `"index":0,"id":5,"function"`},
		{`"index":0,"function"`, `"index":0,"ID":"call_2","function"`},
		{`"index":0,"function"`, `"index":0,"type":"function","function"`},
		{`"index":0,"function"`, `"index":0,"type":null,"function"`},
		{`"index":0,"function"`, `"index":0,"type":5,"function"`},
		{`"index":0,"function"`, `"index":0,"Type":"function","function"`},
		{`"index":0,"function"`, `"index":0,"extra_content":null,"function"`},
		{`"index":0,"function"`, `"index":0,"extra_content":{"google":{"thought_signature":"c2ln"}},"function"`},
		{`"index":0,"function"`, `"index":0,"other":{"a":[1]},"function"`},
		{`"function":{"arguments"`, `"function":{"name":"Read","arguments"`},
		{`"function":{"arguments"`, `"function":{"name":"","arguments"`},
		{`"function":{"arguments"`, `"function":{"name":null,"arguments"`},
		{`"function":{"arguments"`, `"function":{"Name":"Read","arguments"`},
		{`"function":{"arguments"`, `"function":{"name":5,"arguments"`},
		{`"function":{"arguments"`, `"function":{"strict":true,"arguments"`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":null`},
		{`"function":{"arguments":"{\"pa"}`, `"function":[]`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":""}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":null}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":5}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":{"a":1}}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":"th\"}"}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":"plain words"}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":"中文 \u00e9 \ud800"}`},
		{`"function":{"arguments":"{\"pa"}`, "\"function\":{\"arguments\":\"bad \xff\"}"},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":"a","arguments":"b"}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"Arguments":"x"}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"\u0061rguments":"x"}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":"x"},"function":{"arguments":"y"}`},
		{`"function":{"arguments":"{\"pa"}`, `"function":{"arguments":"x"},"function":{}`},
		{`"index":0,"function"`, `"index":1,"index":null,"function"`},
		{`"index":0,"function"`, `"type":"function","index":0,"type":null,"function"`},
		{`"function":{"arguments":"{\"pa"}`, `"Function":{"arguments":"x"}`},
		{`"tool_calls":[{`, `"tool_calls":[{"index":1,"function":{"arguments":"two"}},{`},
		{`"tool_calls":[{`, `"tool_calls":[null,{`},
		{`"tool_calls":[{`, `"tool_calls":null,"tool_calls":[{`},
		{`"tool_calls":[{`, `"Tool_calls":[{`},
		{`"tool_calls":[{`, `"content":"words first","tool_calls":[{`},
		{`"tool_calls":[{`, `"content":"<think>","tool_calls":[{`},
		{`"tool_calls":[{`, `"reasoning_content":"thought","tool_calls":[{`},
		{`"tool_calls":[{`, `"content":null,"role":"assistant","tool_calls":[{`},
		{`"tool_calls":[{`, `"extra_content":{"google":{"thought":true}},"tool_calls":[{`},
		{`]},"finish_reason":null`, `]},"finish_reason":null,"finish_reason":"tool_calls"`},
		{`"finish_reason":null`, `"finish_reason":"tool_calls"`},
		{`"model":"m"`, `"model":"m","usage":{"completion_tokens":3}`},
		{`"choices":[{"index":0,`, `"choices":[{"index":1,`},
		{`"choices":[{"index":0,`, `"choices":[{`},
		{`[{"index":0,"function"`, ` [ { "index" : 0 , "function"`},
		{`}}]}`, `} } ] }`},
	}
	for _, s := range swaps {
		if !strings.Contains(base, s[0]) {
			panic(s[0])
		}
		out = append(out, strings.Replace(base, s[0], s[1], 1))
	}
	return out
}

// chatCallStarts are the states a call's arguments chunk can come in, made
// anew each time: held calls are shared pointers.
func chatCallStarts() []chatDecoder {
	held := func(index int, id, args string) *heldCall {
		h := &heldCall{index: index, id: id, name: "Bash"}
		h.args.WriteString(args)
		return h
	}
	starts := []chatDecoder{
		{started: true, tool: -1},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read", choice: "0"},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read", toolDone: true},
		{started: true, tool: 1, toolID: "call_1", toolName: "Read"},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read", lead: "<thi"},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read", choice: "1"},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read", held: []*heldCall{held(1, "call_2", `{"a`)}},
		{started: true, tool: 0, toolID: "call_1", toolName: "Read", toolDone: true, held: []*heldCall{held(0, "call_9", `{`), held(7, "call_3", "")}},
		{tool: 0},
	}
	for i := range starts {
		for _, h := range starts[i].held {
			if starts[i].heldAt == nil {
				starts[i].heldAt = map[int]*heldCall{}
			}
			starts[i].heldAt[h.index] = h
		}
	}
	return starts
}

// chatDecoderState is a decoder's state as a test compares it: a held
// call's builder by what it holds.
func chatDecoderState(d chatDecoder) string {
	held := d.held
	d.held, d.heldAt = nil, nil // heldAt is the same calls, by their index
	d.leads = growing{}         // lead's own room, which prints as its address
	s := fmt.Sprintf("%#v", d)
	for _, h := range held {
		s += fmt.Sprintf(" held{%d %q %q %q %q}", h.index, h.id, h.sent(), h.name, h.args.String())
	}
	return s
}

// TestChatCallArgsInPlaceAsDecoded: a chunk of a call's arguments read in
// place gives what decoding it whole does and leaves the same state, for
// every variant from every state a call can be in; and the arguments
// chunks a call is made of are read in place.
func TestChatCallArgsInPlaceAsDecoded(t *testing.T) {
	inPlace := 0
	all := append(chatCallVariants(), chatDeltaChunks...)
	for _, data := range all {
		if strings.TrimSpace(data) == "[DONE]" {
			continue // decode ends the stream before either reader
		}
		fasts, wholes := chatCallStarts(), chatCallStarts()
		for i := range fasts {
			got, gotErr := chatDecodes(&fasts[i], data, (*chatDecoder).decode)
			want, wantErr := chatDecodes(&wholes[i], data, (*chatDecoder).decodeWhole)
			if !reflect.DeepEqual(sameMade(got), sameMade(want)) || (gotErr == nil) != (wantErr == nil) {
				t.Errorf("start %d, %s:\n got %#v %v\nwant %#v %v", i, data, got, gotErr, want, wantErr)
			}
			if g, w := chatSame(chatDecoderState(fasts[i])), chatSame(chatDecoderState(wholes[i])); g != w {
				t.Errorf("start %d, %s: left\n%s\nwant\n%s", i, data, g, w)
			}
		}
		if p, ok := chatDeltaInPlace(data); ok && p.call {
			inPlace++
		}
	}
	for _, data := range []string{chatCallVariants()[0], chatDeltaChunks[14], chatArgsChunk} {
		if p, ok := chatDeltaInPlace(data); !ok || !p.call {
			t.Errorf("not read in place: %s", data)
		}
	}
	if inPlace < 15 || inPlace > len(all)-40 {
		t.Fatalf("%d of %d calls read in place: the variants test little", inPlace, len(all))
	}
}

// chatArgsChunk is a call's arguments chunk as DeepSeek and most
// relays send one, its type said again.
const chatArgsChunk = `{"id":"chatcmpl-9","object":"chat.completion.chunk","created":1765850000,"model":"deepseek-v4","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"type":"function","function":{"arguments":"ath\": \"/a\"}"}}]},"logprobs":null,"finish_reason":null}]}`

// TestChatCallArgsAllocateNothing: a call's arguments chunk with no escape
// is read and passed on with no allocation, as a chunk of text is; one
// that escapes costs its unquoting alone.
func TestChatCallArgsAllocateNothing(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	var n int
	emit := func(e Event) { n += len(e.Text) }
	d := &chatDecoder{started: true, tool: 0, toolID: "call_1", toolName: "Read", choice: "0"}
	plain := strings.Replace(chatArgsChunk, `"ath\": \"/a\"}"`, `"ath plain"`, 1)
	if a := testenv.AllocsPerRun(100, func() { d.decode(plain, emit) }); a != 0 {
		t.Errorf("decode: %.0f allocations a plain arguments chunk, want 0", a)
	}
	if a := testenv.AllocsPerRun(100, func() { d.decode(chatArgsChunk, emit) }); a > 2 {
		t.Errorf("decode: %.0f allocations an escaped arguments chunk, want at most 2", a)
	}
}
