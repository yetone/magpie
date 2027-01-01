package gateway

import (
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// anthropicOnceStreams are Anthropic streams with every kind of block the
// decoder keeps state for, and the words that would look like a block's
// start inside a delta.
var anthropicOnceStreams = []string{
	deepSeekWebToolsStream,
	sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":12,"output_tokens":1}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me see."}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"c2ln"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"say {\"type\":\"content_block_start\"} and \\u0041"}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"中文，好。"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":1}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"Read","input":{}}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"a.go\"}"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":2}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"t2","name":"Read","input":{"path":"b.go"}}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"b.go\"}"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":3}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":4,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":4,"delta":{"type":"text_delta","text":"after"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":4}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":40}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`,
	),
	sse(
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"s1","name":"web_search","input":{}}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"go 1.26\"}"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"s1","content":[{"type":"web_search_result","title":"Go","url":"https://go.dev/"}]}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":1}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":2,"content_block":{"type":"server_tool_use","id":"s2","name":"web_fetch","input":{"url":"https://go.dev/"}}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":2}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":3,"content_block":{"type":"web_fetch_tool_result","tool_use_id":"s2","content":{"type":"web_fetch_result","url":"https://go.dev/"}}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":3}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":4,"content_block":{"type":"redacted_thinking","data":"abc"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":4}`,
		`event: ping`+"\n"+`data: {"type":"ping"}`,
		`event: error`+"\n"+`data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
	),
	// a start whose type is escaped is still a start
	sse(
		`event: content_block_start`+"\n"+`data: {"type":"content\u005fblock\u005fstart","index":0,"content_block":{"type":"tool_use","id":"t9","name":"Read","input":{"path":"c.go"}}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"c.go\"}"}}`,
	),
	"data: not json\n\ndata: {\"type\":\"content_block_delta\",\"index\":7,\"delta\":{\"type\":\"text_delta\",\"text\":\"x\"}}\n\n",
}

// TestAnthropicDecoderReadsPlainDeltasOnce: with no server block and no
// whole input open, a block's delta goes straight to decodeAnthropic, and
// every stream gives what reading it whole first gave, events and the
// decoder's state.
func TestAnthropicDecoderReadsPlainDeltasOnce(t *testing.T) {
	run := func(raw string, slow bool) ([]Event, anthropicDecoder) {
		d := anthropicDecoder{server: map[int]bool{}, whole: map[int]bool{}}
		if slow {
			d.server[-1] = true // never plain: every event read whole first
		}
		var out []Event
		for line := range strings.SplitSeq(raw, "\n") {
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				if err := d.decode(data, func(ev Event) { out = append(out, ev) }); err != nil {
					t.Fatalf("decode: %v", err)
				}
			}
		}
		delete(d.server, -1)
		return out, d
	}
	kinds := map[EventKind]bool{}
	for i, s := range anthropicOnceStreams {
		got, gd := run(s, false)
		want, wd := run(s, true)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("stream %d:\n got %+v\nwant %+v", i, got, want)
		}
		if !reflect.DeepEqual(gd, wd) {
			t.Errorf("stream %d: decoder %+v, read whole first %+v", i, gd, wd)
		}
		for _, ev := range got {
			kinds[ev.Kind] = true
		}
	}
	// what only the decoder's own state gives, checked apart from the
	// slow run, which an edit to the fast path changes too
	tools, _ := run(anthropicOnceStreams[1], false)
	var args []string
	for _, ev := range tools {
		if ev.Kind == KToolArgs {
			args = append(args, ev.Text)
		}
	}
	if want := []string{`{"path":`, `"a.go"}`, `{"path":"b.go"}`}; !reflect.DeepEqual(args, want) {
		t.Errorf("tool arguments %q, want %q: a whole input is sent once, its deltas dropped", args, want)
	}
	server, _ := run(anthropicOnceStreams[2], false)
	var search, block string
	for _, ev := range server {
		if ev.Kind == KSearch && search == "" {
			search = ev.Text
		}
		if ev.Kind == KServerBlock && block == "" {
			block = ev.Text
		}
	}
	if search != "go 1.26" || !strings.Contains(block, `"query":"go 1.26"`) {
		t.Errorf("search %q, server block %s: a server block's input deltas were not kept", search, block)
	}
	for _, k := range []EventKind{KStart, KText, KThink, KSig, KToolStart, KToolArgs, KSearch, KServerBlock, KSealed, KStop, KUsage, KError} {
		if !kinds[k] {
			t.Errorf("no event of kind %v: the streams test less than they say", k)
		}
	}
}

// TestAnthropicPlainDeltaDecodedOnce: a text delta costs what
// decodeAnthropic alone costs; it was read whole twice.
func TestAnthropicPlainDeltaDecodedOnce(t *testing.T) {
	d := &anthropicDecoder{server: map[int]bool{0: false}, whole: map[int]bool{0: false}}
	data := `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello there, how are you?"}}`
	emit := func(Event) {}
	once := testenv.AllocsPerRun(100, func() { decodeAnthropic(data, emit) })
	if n := testenv.AllocsPerRun(100, func() { d.decode(data, emit) }); n != once && !raceOn {
		t.Fatalf("decode: %.0f allocations, decodeAnthropic alone %.0f", n, once)
	}
}
