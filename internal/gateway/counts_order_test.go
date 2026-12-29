package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A client is told the counts of the whole reply: those said while the model
// was thinking come before those at its end, not after them.
func TestCountsOfTheThinkingComeFirst(t *testing.T) {
	const stream = `data: {"id":"c","choices":[{"index":0,"delta":{"reasoning_content":"hm"}}],"usage":{"prompt_tokens":9,"completion_tokens":2}}

data: {"id":"c","choices":[{"index":0,"delta":{"content":"hello"}}]}

data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":57}}

data: [DONE]

`
	for _, c := range []struct{ name, path, ask, want string }{
		{"messages", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":1000,"messages":[{"role":"user","content":"hi"}]}`, `"output_tokens":57`},
		{"responses", "/v1/responses", `{"model":"fake/m1","stream":true,"input":"hi"}`, `"output_tokens":57`},
	} {
		t.Run(c.name, func(t *testing.T) {
			setup(t, provider.Chat, &fake{t: t, reply: stream})
			code, got := post(t, c.path, c.ask)
			if code != 200 || !strings.Contains(got, "hello") || !strings.Contains(got, c.want) {
				t.Errorf("%d, not told %s:\n%s", code, c.want, got)
			}
		})
	}
}
