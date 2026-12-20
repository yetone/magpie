package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Infinitary's connection file asks for the short prompt cache on
// Responses (internal/agent/infinitary.go, infinitaryCache; Arobotmaster,
// #10853), and pi-ai then sends the session's id as prompt_cache_key
// (openai-responses.js buildParams). Asked at the address the file names,
// <gateway>/agent/infinitary/v1, the key reaches a Responses relay as Pi
// sent it, and a Chat relay the request is translated for too, so what the
// file claims is what the upstream is asked.
func TestInfinitaryPromptCacheKeyReachesTheUpstream(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known { return []usage.Known{{ID: "infinitary", Names: []string{"infinitary"}}} }
	t.Cleanup(func() { usage.PluginAgents = was })
	// as pi-ai 1.10.0 builds it for a model with cacheRetention short
	const sent = `{"model":"fake/m1","stream":true,"store":false,"prompt_cache_key":"session-7f3a",
	  "instructions":"You are the first mate","reasoning":{"effort":"medium","summary":"auto"},"include":["reasoning.encrypted_content"],
	  "input":[{"role":"user","content":[{"type":"input_text","text":"hello"}]}]}`
	for _, c := range []struct {
		name  string
		proto provider.Protocol
		reply string
	}{
		{"responses relay", provider.Responses, sse(
			`data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress","output":[]}}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}}`,
			`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[]}}`)},
		{"chat relay", provider.Chat, sse(
			`data: {"id":"c1","model":"m1","choices":[{"delta":{"content":"OK"}}]}`,
			`data: {"id":"c1","choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`data: [DONE]`)},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, reply: c.reply}
			setup(t, c.proto, f)
			rec := httptest.NewRecorder()
			r := httptest.NewRequest("POST", "http://127.0.0.1:3425/agent/infinitary/v1/responses", strings.NewReader(sent))
			r.RemoteAddr = "127.0.0.1:50000"
			r.Header.Set("Authorization", "Bearer magpie-infinitary")
			r.Header.Set("Content-Type", "application/json")
			lanGuard(New().Handler()).ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Fatalf("%d %s\nrelay got %s", rec.Code, rec.Body, f.got)
			}
			var q struct {
				PromptCacheKey string `json:"prompt_cache_key"`
			}
			if err := json.Unmarshal(f.got, &q); err != nil {
				t.Fatalf("%v: %s", err, f.got)
			}
			if q.PromptCacheKey != "session-7f3a" {
				t.Errorf("the relay was asked with prompt_cache_key %q: %s", q.PromptCacheKey, f.got)
			}
		})
	}
}
