package gateway

import (
	"fmt"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A provider's reply that counts fewer than no tokens, or more than any
// call could use, is not booked as it says: a key's limits and a
// provider's budgets add these rows up, so one reply of -1,000,000 tokens
// gave a million of them back, and two of 9e18 ran the sum over.
func TestReplysCountsAreHeld(t *testing.T) {
	const most = 1_000_000_000_000
	stream := func(n int64) string {
		return fmt.Sprintf(`event: message_start
data: {"type":"message_start","message":{"id":"a","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":7,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":%[1]d,"cache_read_input_tokens":%[1]d,"cache_creation_input_tokens":%[1]d,"output_tokens":%[1]d}}

event: message_stop
data: {"type":"message_stop"}

`, n)
	}
	whole := map[provider.Protocol]string{
		provider.Anthropic: `{"id":"a","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":%[1]d,"output_tokens":%[1]d,"cache_read_input_tokens":%[1]d,"cache_creation_input_tokens":%[1]d}}`,
		provider.Chat:      `{"id":"c","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":%[1]d,"completion_tokens":%[1]d,"prompt_tokens_details":{"cached_tokens":%[1]d}}}`,
		provider.Responses: `{"id":"r","object":"response","status":"completed","model":"m1","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":%[1]d,"output_tokens":%[1]d,"input_tokens_details":{"cached_tokens":%[1]d}}}`,
	}
	asked := map[string]string{
		"/v1/chat/completions": `{"model":"fake/m1","stream":%v,"messages":[{"role":"user","content":"hi"}]}`,
		"/v1/messages":         `{"model":"fake/m1","stream":%v,"max_tokens":50,"messages":[{"role":"user","content":"hi"}]}`,
		"/v1/responses":        `{"model":"fake/m1","stream":%v,"input":"hi"}`,
	}
	check := func(t *testing.T, proto provider.Protocol, f *fake, streams bool) {
		for path, body := range asked {
			t.Run(path, func(t *testing.T) {
				fresh(t)
				f.t = t
				setup(t, proto, f)
				if code, out := post(t, path, fmt.Sprintf(body, streams)); code != 200 {
					t.Fatalf("%d %s", code, out)
				}
				var rows []usage.Record
				waitFor(t, "the call's row", func() bool { rows = usage.Load(time.Time{}); return len(rows) > 0 })
				for _, r := range rows {
					for _, n := range []int{r.Input, r.Output, r.CacheRead, r.CacheWrite, r.CacheWrite1h, r.Reasoning} {
						if n < 0 || n > most {
							t.Fatalf("booked in %d, out %d, cache read %d, written %d (an hour %d), reasoning %d",
								r.Input, r.Output, r.CacheRead, r.CacheWrite, r.CacheWrite1h, r.Reasoning)
						}
					}
				}
			})
		}
	}
	for what, n := range map[string]int64{"below nothing": -1_000_000, "past any call": 9_000_000_000_000_000_000} {
		t.Run(what, func(t *testing.T) {
			t.Run("a stream", func(t *testing.T) { check(t, provider.Anthropic, &fake{reply: stream(n)}, true) })
			for proto, reply := range whole {
				t.Run("a whole "+string(proto), func(t *testing.T) {
					check(t, proto, &fake{reply: fmt.Sprintf(reply, n), ctype: "application/json"}, false)
				})
			}
		})
	}
}
