package gateway

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// TestSniffOnceReadsAsTwo: a streamed event decoded once (sniffOnce)
// gives what its two decodes gave, the head and the protocol's part, and
// an event either of them fails is left to them (decode says false).
func TestSniffOnceReadsAsTwo(t *testing.T) {
	odd := []string{
		`{"type":5}`,
		`{"type":"x","type":"message_stop"}`,
		`{"usage":"lots"}`,
		`{"response":"done"}`,
		`{"error":{"type":"overloaded_error","message":"Overloaded"}}`,
		`{"Type":"message_stop","ERROR":null}`,
		`{"type":"error","error":"bad","response":{"error":{"code":"x"}}}`,
		`{"message":[1]}`,
		`{"sequence_number":"7"}`,
		`{"usageMetadata":{"promptTokenCount":"3"}}`,
		`{"responseId":"r","response":{"error":1}}`,
		`{"id":1}`,
		`{"model":null,"id":null}`,
		`not json`,
		`[]`,
		`{"type":"response.failed","response":{"id":"resp_1","error":{"code":"server_error","message":"boom"},"usage":{"input_tokens":3}}}`,
	}
	cases := []struct {
		proto  provider.Protocol
		part   func(*sniffOnce) any
		fresh  func() any
		events []string
	}{
		{provider.Anthropic, func(o *sniffOnce) any { return o.Messages }, func() any { return &sniffMessages{} }, []string{
			`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-x","content":[],"usage":{"input_tokens":4,"cache_read_input_tokens":2,"output_tokens":1}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"a \"model\": \"y\""}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":60}}`,
			`{"type":"message_stop"}`,
		}},
		{provider.Chat, func(o *sniffOnce) any { return o.Chat }, func() any { return &sniffChat{} }, []string{
			`{"id":"chatcmpl-1","object":"chat.completion.chunk","model":"gpt-x","choices":[{"index":0,"delta":{"content":"hi"}}]}`,
			`{"id":"chatcmpl-1","model":"gpt-x","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":60,"prompt_tokens_details":{"cached_tokens":20}}}`,
			`{"error":{"message":"rate limited","code":429}}`,
		}},
		{provider.Responses, func(o *sniffOnce) any { return o.Responses }, func() any { return &sniffResponses{} }, []string{
			`{"type":"response.created","sequence_number":0,"response":{"id":"resp_1","created_at":1700000000.5,"model":"gpt-5","reasoning":{"context":"all"}}}`,
			`{"type":"response.output_text.delta","sequence_number":3,"item_id":"msg_1","delta":"hi"}`,
			`{"type":"response.completed","sequence_number":9,"response":{"id":"resp_1","model":"gpt-5","usage":{"input_tokens":100,"output_tokens":60,"input_tokens_details":{"cached_tokens":5}}}}`,
		}},
		{provider.Gemini, func(o *sniffOnce) any { return o.Gemini }, func() any { return &sniffGemini{} }, []string{
			`{"candidates":[{"content":{"parts":[{"text":"hi"}]}}],"responseId":"r1","modelVersion":"gemini-x","usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4,"thoughtsTokenCount":1,"cachedContentTokenCount":2}}`,
		}},
	}
	for _, c := range cases {
		once := 0
		// one union for every event, as a reply's sniffer keeps one: what
		// an event before read is not left in the next
		un := new(sniffUnion)
		for i, ev := range append(append([]string{}, c.events...), odd...) {
			var o sniffOnce
			ok := o.decode(c.proto, []byte(ev), un)
			var head sniffHead
			herr := json.Unmarshal([]byte(ev), &head)
			part := c.fresh()
			perr := json.Unmarshal([]byte(ev), part)
			if i < len(c.events) && !ok {
				t.Errorf("%s: a plain event was read in two: %s", c.proto, ev)
			}
			if !ok {
				continue
			}
			once++
			if herr != nil || perr != nil {
				t.Errorf("%s: read once, but its two decodes fail (%v, %v): %s", c.proto, herr, perr, ev)
				continue
			}
			if !reflect.DeepEqual(o.head, head) {
				t.Errorf("%s: head %+v, two decodes give %+v: %s", c.proto, o.head, head, ev)
			}
			if got, want := c.part(&o), reflect.ValueOf(part).Elem().Interface(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: part %+v, two decodes give %+v: %s", c.proto, got, want, ev)
			}
		}
		if once < len(c.events) {
			t.Errorf("%s: %d events read once", c.proto, once)
		}
	}
}

// TestSniffStreamAllocates: reading a streamed reply's usage costs a few
// allocations an event, not one decode and one data buffer for each of
// its reads, nor a new line buffer every few writes (about 3,000 for
// this reply before the single decode, 886 before the buffer was kept,
// 423 before the union was, 216 now).
func TestSniffStreamAllocates(t *testing.T) {
	stream := plainAnthropicStream(200)
	var u Usage
	allocs := testenv.AllocsPerRun(10, func() {
		s := newSniffer(provider.Anthropic, "text/event-stream")
		for at := 0; at < len(stream); at += 512 {
			s.write(stream[at:min(at+512, len(stream))])
		}
		u = s.usage()
	})
	if u.Output != 60 || u.ResponseID != "msg_1" {
		t.Fatalf("usage %+v", u)
	}
	t.Logf("a reply of 206 events: %.0f allocations", allocs)
	// -race allocates for itself and lets sync.Pool drop what is put back
	// (375 there when this was written)
	limit := 350.0
	if raceOn {
		limit = 650
	}
	if allocs > limit {
		t.Fatalf("a reply of 206 events made %.0f allocations, want at most %.0f", allocs, limit)
	}
}

// TestSniffChunksReadAsWhole: a stream read in chunks of any size, with
// the caller's buffer written over after each write, gives the usage and
// the end it gives read whole. The sniffer reads a write's whole lines
// where they are, holds only what is left of a line between writes, and
// lets a buffer a line of over 64 KB grew go.
func TestSniffChunksReadAsWhole(t *testing.T) {
	long := `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + strings.Repeat("x", 90<<10) + `"}}`
	cases := []struct {
		proto  provider.Protocol
		stream string
	}{
		{provider.Anthropic, string(plainAnthropicStream(40))},
		{provider.Anthropic, strings.Replace(string(plainAnthropicStream(20)), "event: content_block_stop\n", "event: content_block_delta\ndata: "+long+"\n\nevent: content_block_delta\ndata: "+long+"\n\nevent: content_block_stop\n", 1)},
		{provider.Anthropic, strings.ReplaceAll(string(plainAnthropicStream(20)), "\n", "\r\n")},
		{provider.Chat, "data: {\"id\":\"c1\",\"model\":\"gpt-x\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}]}\n\n" +
			"data: {\"id\":\"c1\",\"model\":\"gpt-x\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"" + strings.Repeat("y", 70<<10) + "\"}}]}\n\n" +
			"data: {\"id\":\"c1\",\"model\":\"gpt-x\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
			"data: {\"id\":\"c1\",\"model\":\"gpt-x\",\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":60}}\n\ndata: [DONE]\n\n"},
		{provider.Responses, "event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_1\",\"created_at\":1700000000,\"model\":\"gpt-5\"}}\n\n" +
			"event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":1,\"delta\":\"hi\"}\n\n" +
			"event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":2,\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-5\",\"status\":\"completed\",\"usage\":{\"input_tokens\":100,\"output_tokens\":60}}}\n\n"},
	}
	for i, c := range cases {
		whole := newSniffer(c.proto, "text/event-stream")
		whole.write([]byte(c.stream))
		want, wantEnd := whole.usage(), whole.whole()
		if want.Output != 60 || !wantEnd {
			t.Fatalf("case %d read whole: usage %+v, ended %v", i, want, wantEnd)
		}
		for _, n := range []int{1, 2, 7, 13, 100, 512, 4096, 70 << 10, len(c.stream)} {
			s := newSniffer(c.proto, "text/event-stream")
			b := make([]byte, n)
			for at := 0; at < len(c.stream); at += n {
				m := copy(b, c.stream[at:])
				s.write(b[:m])
				for j := range b[:m] {
					b[j] = '\n' // the caller's buffer is written over
				}
			}
			if got, end := s.usage(), s.whole(); !reflect.DeepEqual(got, want) || end != wantEnd {
				t.Fatalf("case %d in chunks of %d: usage %+v ended %v, read whole %+v ended %v", i, n, got, end, want, wantEnd)
			}
		}
	}
}

// TestUpstreamStopKeptReadsAsNew: upstreamStopIn reading a stream's
// events into the one stopFacts its sniffer keeps says of each what
// upstreamStop says reading it alone.
func TestUpstreamStopKeptReadsAsNew(t *testing.T) {
	events := []string{
		`{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"length"}]}`,
		`{"choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
		`{"type":"message_delta","stop_reason":"max_tokens"}`,
		`{"type":"content_block_delta","delta":{"type":"text_delta","text":"stop_reason\""}}`,
		`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
		`{"type":"response.in_progress","response":{"status":"in_progress"}}`,
		`{"type":"response.output_text.delta","delta":"x"}`,
		`{"stop_reason":5}`,
		`{"choices":[{"finish_reason":"stop"}]}`,
		`{"choices":[]}`,
	}
	var v stopFacts
	for i := range 2 {
		for _, ev := range events {
			if got, want := upstreamStopIn([]byte(ev), &v), upstreamStop([]byte(ev)); got != want {
				t.Fatalf("round %d: kept %q, alone %q: %s", i, got, want, ev)
			}
		}
	}
}

// TestMayStopSkipsNoStop: the check that lets an event past without a
// decode (mayStop) never skips one whose decode names a stop, and an
// event of a stream's middle (a Responses delta, a Chat chunk whose
// finish_reason is null) is read without allocating at all. Each such
// event was decoded for its stop, a Responses delta by encoding/json.
func TestMayStopSkipsNoStop(t *testing.T) {
	events := []string{
		`{"type":"message_start","message":{"id":"m","stop_reason":null,"usage":{"input_tokens":3}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
		`{"type":"message_delta","delta":{"stop_reason": "max_tokens"}}`,
		`{"type":"response.created","response":{"id":"r","status":"in_progress"}}`,
		`{"type":"response.output_text.delta","item_id":"i","output_index":0,"content_index":0,"delta":"status\" finish_reason\" x","sequence_number":4}`,
		`{"type":"response.output_item.done","item":{"id":"i","status":"completed"}}`,
		`{"type":"response.completed","response":{"id":"r","status":"completed","usage":{"input_tokens":1}}}`,
		`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`,
		`{"type":"response.failed","response":{"status":"failed","error":{"code":"x"}}}`,
		`{"id":"c","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":null}]}`,
		`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":null,"native_finish_reason":null}]}`,
		`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason" : null}]}`,
		`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":null,"native_finish_reason":"stop"},{"index":1,"finish_reason":"length"}]}`,
		`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1}}`,
		`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":""}]}`,
		`{"candidates":[{"content":{"parts":[{"text":"x"}]},"finishReason":"STOP"}]}`,
		`[DONE]`,
		``,
	}
	for _, e := range events {
		var v stopFacts
		want := ""
		if decodeJSON([]byte(e), &v) == nil {
			want = v.stop()
		}
		if got := upstreamStop([]byte(e)); got != want {
			t.Errorf("%s: upstreamStop %q, its decode %q", e, got, want)
		}
		if want != "" && !mayStop([]byte(e)) {
			t.Errorf("%s: names %q, but mayStop skips it", e, want)
		}
	}
	var v stopFacts
	for _, e := range []string{events[1], events[5], events[10], events[11]} {
		b := []byte(e)
		if n := testenv.AllocsPerRun(20, func() { upstreamStopIn(b, &v) }); n != 0 {
			t.Errorf("%s: %.0f allocations, want none", e, n)
		}
	}
}

// TestSniffHoldsNoViewOfItsBuffer: what a sniffer holds of a reply (its
// id, model, reasoning context) is read from events whose strings are
// the buffer's own bytes (sniffOnce.decode), and is still what the reply
// said after later events have written over that buffer. Each value is
// named only early in the stream, the rest being long text that would
// show through a view.
func TestSniffHoldsNoViewOfItsBuffer(t *testing.T) {
	// the first event is the longest, so each later one is written into
	// the same bytes (flushEvent keeps the buffer)
	z, pad := strings.Repeat("z", 100), strings.Repeat("p", 600)
	var msgs, chat, resp, gem strings.Builder
	msgs.WriteString("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_keep\",\"model\":\"claude-keep\",\"usage\":{\"input_tokens\":3}},\"pad\":\"" + pad + "\"}\n\n")
	chat.WriteString("data: {\"id\":\"chatcmpl-keep\",\"model\":\"gpt-keep\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"a\"}}],\"pad\":\"" + pad + "\"}\n\n")
	resp.WriteString("event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_keep\",\"model\":\"gpt-5-keep\",\"status\":\"in_progress\",\"reasoning\":{\"context\":\"ctx-keep\"}},\"pad\":\"" + pad + "\"}\n\n")
	gem.WriteString("data: {\"responseId\":\"g-keep\",\"modelVersion\":\"gemini-keep\",\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"a\"}]}}],\"pad\":\"" + pad + "\"}\n\n")
	for i := range 40 {
		fmt.Fprintf(&msgs, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"%s%d\"}}\n\n", z, i)
		fmt.Fprintf(&chat, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"%s%d\"}}]}\n\n", z, i)
		fmt.Fprintf(&resp, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":%d,\"delta\":\"%s\"}\n\n", i+1, z)
		fmt.Fprintf(&gem, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"%s%d\"}]}}]}\n\n", z, i)
	}
	cases := []struct {
		proto                         provider.Protocol
		stream, id, model, respID, rc string
	}{
		{provider.Anthropic, msgs.String(), "msg_keep", "claude-keep", "", ""},
		{provider.Chat, chat.String(), "chatcmpl-keep", "gpt-keep", "", ""},
		{provider.Responses, resp.String(), "resp_keep", "gpt-5-keep", "resp_keep", "ctx-keep"},
		{provider.Gemini, gem.String(), "g-keep", "gemini-keep", "", ""},
	}
	for _, c := range cases {
		for _, n := range []int{1, 7, 64, 512, len(c.stream)} {
			s := newSniffer(c.proto, "text/event-stream")
			b := make([]byte, n)
			for at := 0; at < len(c.stream); at += n {
				m := copy(b, c.stream[at:])
				s.write(b[:m])
				for j := range b[:m] {
					b[j] = 'q'
				}
			}
			if s.u.ResponseID != c.id || s.served != c.model || s.resp.id != c.respID || c.rc != "" && s.u.reasoningContext != c.rc {
				t.Errorf("%v in chunks of %d: id %q model %q response %q context %q, want %q %q %q %q",
					c.proto, n, s.u.ResponseID, s.served, s.resp.id, s.u.reasoningContext, c.id, c.model, c.respID, c.rc)
			}
		}
	}
}

// TestSniffStreamsAllocateNothingAnEvent: reading a streamed reply's
// usage allocates a few times a reply, not once an event, in each
// protocol: an event's strings are read in place (sniffOnce.decode), a
// Chat chunk's choices one at a time into one slot (chatTail.see) and a
// Responses event's sequence_number from its bytes (seqOf). Each of the
// three was an allocation in every event.
func TestSniffStreamsAllocateNothingAnEvent(t *testing.T) {
	const n = 400
	var chat, resp strings.Builder
	chat.WriteString("data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-x\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n")
	resp.WriteString("event: response.created\ndata: {\"type\":\"response.created\",\"sequence_number\":0,\"response\":{\"id\":\"resp_1\",\"created_at\":1700000000,\"model\":\"gpt-5\",\"status\":\"in_progress\"}}\n\n")
	for i := range n {
		fmt.Fprintf(&chat, "data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-x\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"word%d \"},\"finish_reason\":null}]}\n\n", i)
		fmt.Fprintf(&resp, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":%d,\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"word%d \"}\n\n", i+1, i)
	}
	chat.WriteString("data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-x\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"id\":\"chatcmpl-1\",\"model\":\"gpt-x\",\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":60}}\n\ndata: [DONE]\n\n")
	fmt.Fprintf(&resp, "event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":%d,\"response\":{\"id\":\"resp_1\",\"model\":\"gpt-5\",\"status\":\"completed\",\"usage\":{\"input_tokens\":100,\"output_tokens\":60}}}\n\n", n+1)
	cases := []struct {
		proto  provider.Protocol
		stream []byte
	}{
		{provider.Anthropic, plainAnthropicStream(n)},
		{provider.Chat, []byte(chat.String())},
		{provider.Responses, []byte(resp.String())},
	}
	for _, c := range cases {
		var s *usageSniffer
		allocs := testenv.AllocsPerRun(10, func() {
			s = newSniffer(c.proto, "text/event-stream")
			for at := 0; at < len(c.stream); at += 512 {
				s.write(c.stream[at:min(at+512, len(c.stream))])
			}
		})
		if u := s.usage(); u.Output != 60 || u.ResponseID == "" || !s.whole() {
			t.Fatalf("%v: usage %+v, ended %v", c.proto, u, s.whole())
		}
		if c.proto == provider.Responses && s.resp.next != n+2 {
			t.Errorf("responses: next sequence_number %d, want %d", s.resp.next, n+2)
		}
		t.Logf("%v: a reply of %d events: %.0f allocations", c.proto, n+2, allocs)
		if raceOn {
			continue // -race allocates for itself
		}
		// 11 to 14 when this was written; one an event was 400 and more
		if allocs > 40 {
			t.Errorf("%v: a reply of %d events made %.0f allocations, want at most 40", c.proto, n+2, allocs)
		}
	}
}

// TestSeqOfReadsAsFloat: seqOf reads a sequence_number as decoding it
// into a *float64 did, and calls none what that decode left nil or
// failed on: the event is read now, and only its sequence_number is
// none.
func TestSeqOfReadsAsFloat(t *testing.T) {
	for _, raw := range []string{`0`, `7`, `-3`, `12.9`, `1e3`, `1E2`, `-0`, `9007199254740993`, `1e400`, `null`, `"7"`, `true`, `{}`, `[1]`, ``} {
		got, ok := seqOf(json.RawMessage(raw))
		var f *float64
		err := json.Unmarshal([]byte(raw), &f)
		switch {
		case err != nil || f == nil:
			if ok {
				t.Errorf("%q: read as %d, decoding it gave none (%v)", raw, got, err)
			}
		case !ok || got != int64(*f):
			t.Errorf("%q: read as %d (%v), decoding it gave %d", raw, got, ok, int64(*f))
		}
	}
	// an odd one costs the event nothing else: its usage is still read
	s := newSniffer(provider.Responses, "text/event-stream")
	s.write([]byte("event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":\"7\",\"response\":{\"id\":\"resp_1\",\"usage\":{\"input_tokens\":5,\"output_tokens\":6}}}\n\n"))
	if u := s.usage(); u.Output != 6 || s.resp.next != 0 {
		t.Errorf("usage %+v, next %d", u, s.resp.next)
	}
}
