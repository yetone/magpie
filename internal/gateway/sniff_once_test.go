package gateway

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/provider"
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
		for i, ev := range append(append([]string{}, c.events...), odd...) {
			var o sniffOnce
			ok := o.decode(c.proto, []byte(ev))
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
// its reads (about 3,000 for this reply before, 886 now).
func TestSniffStreamAllocates(t *testing.T) {
	stream := plainAnthropicStream(200)
	var u Usage
	allocs := testing.AllocsPerRun(10, func() {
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
	// (1,039 there when this was written)
	limit := 1300.0
	if raceOn {
		limit = 2600
	}
	if allocs > limit {
		t.Fatalf("a reply of 206 events made %.0f allocations, want at most %.0f", allocs, limit)
	}
}
