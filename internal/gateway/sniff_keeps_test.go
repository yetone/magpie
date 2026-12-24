package gateway

import (
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What a reply's sniffer keeps of an event is a copy of it: an event is
// read where it lies, and the buffer it lies in is written over by the
// next read. An advisor call's model was the event's own bytes, and its
// usage row could name a model of whatever came after it.
func TestSnifferKeepsNoneOfAWrite(t *testing.T) {
	advised := advisedReply(true)
	for _, c := range []struct {
		name  string
		proto provider.Protocol
		body  string
		want  func(s *usageSniffer, u Usage) bool
	}{
		{"messages", provider.Anthropic, advised, func(s *usageSniffer, u Usage) bool {
			return u.ResponseID == "msg_1" && u.Served == "claude-sonnet-5-5" && u.Stop == "end_turn" &&
				u.advised != nil && len(u.advised.calls) == 1 && u.advised.calls[0].served == "claude-opus-5-5"
		}},
		{"responses", provider.Responses, sse(
			`event: response.created`+"\n"+`data: {"type":"response.created","sequence_number":0,"response":{"id":"resp_1","created_at":1766570000,"model":"gpt-6","status":"in_progress","reasoning":{"context":"all_turns"}}}`,
			`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","sequence_number":1,"item_id":"msg_1","output_index":0,"content_index":0,"delta":"ok"}`,
			`event: response.incomplete`+"\n"+`data: {"type":"response.incomplete","sequence_number":2,"response":{"id":"resp_1","created_at":1766570000,"model":"gpt-6","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"service_tier":"priority","usage":{"input_tokens":9,"output_tokens":3,"quota":{"model":"gpt-6-counted"}}}}`),
			func(s *usageSniffer, u Usage) bool {
				return u.ResponseID == "resp_1" && s.resp.id == "resp_1" && u.Served == "gpt-6" && u.Stop == "incomplete: max_output_tokens" &&
					u.Tier == "priority" && u.reasoningContext == "all_turns" && u.Counted == "gpt-6-counted"
			}},
		{"chat", provider.Chat, sse(
			`data: {"id":"chatcmpl-1","model":"gpt-6","service_tier":"flex","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]}`,
			`data: {"id":"chatcmpl-1","model":"gpt-6","choices":[{"index":0,"delta":{},"finish_reason":"length"}],"usage":{"prompt_tokens":9,"completion_tokens":3,"quota":{"model":"gpt-6-counted"}}}`,
			`data: {"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`,
			`data: [DONE]`),
			func(s *usageSniffer, u Usage) bool {
				return u.ResponseID == "chatcmpl-1" && u.Served == "gpt-6" && u.Stop == "length" && u.Tier == "flex" &&
					u.Counted == "gpt-6-counted" && u.ErrType == "rate_limit_error" && s.failed != ""
			}},
		{"gemini", provider.Gemini, sse(
			`data: {"responseId":"r1","modelVersion":"gemini-3","candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`,
			`data: {"responseId":"r1","modelVersion":"gemini-3","candidates":[{"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":3}}`),
			func(s *usageSniffer, u Usage) bool { return u.ResponseID == "r1" && u.Served == "gemini-3" }},
	} {
		read := func(size int, spoil bool) (*usageSniffer, Usage) {
			s := newSniffer(c.proto, "text/event-stream")
			for left := c.body; left != ""; {
				n := min(size, len(left))
				b := []byte(left[:n])
				left = left[n:]
				s.write(b)
				if spoil {
					for i := range b {
						b[i] = 0xDB
					}
				}
			}
			return s, s.usage()
		}
		ws, want := read(len(c.body), false)
		if !c.want(ws, want) {
			t.Fatalf("%s: the reply isn't read as it says: %+v, failed %q", c.name, want, ws.failed)
		}
		for _, size := range []int{len(c.body), 997, 200, 64, 7} {
			s, u := read(size, true)
			if !reflect.DeepEqual(u, want) || s.failed != ws.failed || s.resp != ws.resp {
				t.Errorf("%s in writes of %d, each written over after: %+v, failed %q, resp %+v\nwant %+v, failed %q, resp %+v",
					c.name, size, u, s.failed, s.resp, want, ws.failed, ws.resp)
			}
		}
	}
}
