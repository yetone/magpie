package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// How many searches a reply ran is its vendor's word, in its usage. A
// Responses client is given an item for each, so a reply of a few hundred
// bytes that counted 100,000 was answered with 100,000 items, each told by
// three events of a stream, and one that counted billions with no end to
// them until magpie had no memory left.
func TestClaimedSearchesAreBounded(t *testing.T) {
	const many = 100_000
	replies := map[string]struct {
		proto         provider.Protocol
		whole, stream string
	}{
		"Anthropic": {provider.Anthropic,
			`{"id":"m","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2,"server_tool_use":{"web_search_requests":%d}}}`,
			sse(`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":5,"output_tokens":1}}}`,
				`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
				`data: {"type":"content_block_stop","index":0}`,
				`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2,"server_tool_use":{"web_search_requests":%d}}}`,
				`data: {"type":"message_stop"}`)},
		"Chat": {provider.Chat,
			`{"id":"c","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7,"magpie_searches":%d}}`,
			sse(`data: {"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"}}]}`,
				`data: {"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7,"magpie_searches":%d}}`,
				`data: [DONE]`)},
	}
	for name, r := range replies {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s stream=%t", name, stream), func(t *testing.T) {
				ask := func(claimed int) (string, int) {
					t.Helper()
					f := &fake{t: t, reply: fmt.Sprintf(r.whole, claimed), ctype: "application/json"}
					if stream {
						f = &fake{t: t, reply: fmt.Sprintf(r.stream, claimed)}
					}
					setup(t, r.proto, f)
					code, body := post(t, "/v1/responses", fmt.Sprintf(`{"model":"fake/m1","stream":%t,"input":"hi"}`, stream))
					if code != 200 || !strings.Contains(body, "hi") {
						t.Fatalf("%d %.300s", code, body)
					}
					// a stream lists every item again in the response it ends with
					if _, end, ok := strings.Cut(body, "event: response.completed"); ok {
						body = end
					} else if stream {
						t.Fatalf("the stream has no end: %.300s", body)
					}
					return body, strings.Count(body, `"web_search_call"`)
				}
				if _, n := ask(3); n != 3 {
					t.Errorf("3 searches told as %d items", n)
				}
				if body, n := ask(many); n > 1000 {
					t.Errorf("a claim of %d searches made %d items, %d bytes at the reply's end", many, n, len(body))
				}
			})
		}
	}
}
