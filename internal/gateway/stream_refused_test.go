package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// #10957: a routing group whose first member rejects non-streaming requests
// with a 400 (Chinese or English stream-required wording).
//   - By default, passthrough marks the member stream-only and transparently
//     asks it streamed, assembling a non-streaming JSON body for the client.
//   - When the first member cannot be upgraded in place (e.g. StreamOff),
//     the group falls back to the next member that accepts non-streaming
//     requests without resting the first member.
func TestStreamOnlyGroupNonStreaming(t *testing.T) {
	reset := func(t *testing.T) {
		t.Helper()
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Setenv("XDG_CACHE_HOME", t.TempDir())
		restingUntil.Lock()
		restingUntil.m = map[string]time.Time{}
		restingUntil.Unlock()
	}

	t.Run("fallback when stream-only member is held whole (StreamOff)", func(t *testing.T) {
		reset(t)
		var firstWhole, secondWhole atomic.Int32
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if gjson.GetBytes(b, "stream").Bool() {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"from-first-stream\"}}]}\n\ndata: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				return
			}
			firstWhole.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"当前渠道仅支持流式输出","type":"invalid_request_error"}}`)
		}))
		defer first.Close()

		second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			secondWhole.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"2","object":"chat.completion","model":"gpt-6.3-astra","choices":[{"index":0,"message":{"role":"assistant","content":"from-second-whole"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
		}))
		defer second.Close()

		for _, p := range []provider.Provider{
			{ID: "p1", Name: "StreamOnly", Chat: first.URL + "/v1", Key: "k1", Models: []string{"gpt-6.3-astra"}, StreamOff: true},
			{ID: "p2", Name: "WholeOK", Chat: second.URL + "/v1", Key: "k2", Models: []string{"gpt-6.3-astra"}},
		} {
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
		}
		if err := provider.SaveGroup(provider.Group{
			ID: "g1", Name: "G1", Routing: "order",
			Members: []string{"p1/gpt-6.3-astra", "p2/gpt-6.3-astra"},
		}); err != nil {
			t.Fatal(err)
		}

		s := New()
		// 1. Non-streaming request gets 400 from p1 (StreamOff prevents local stream upgrade) and falls back to p2.
		code, body := postTo(t, s, "/v1/chat/completions", `{"model":"group/g1","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || !strings.Contains(body, "from-second-whole") {
			t.Fatalf("stream=false fallback: %d %s", code, body)
		}
		if firstWhole.Load() < 1 || secondWhole.Load() != 1 {
			t.Fatalf("expected p1(whole)>=1 p2(whole)=1, got %d and %d", firstWhole.Load(), secondWhole.Load())
		}
		// 2. p1 was NOT rested: restingUntil has no active rest for p1.
		restingUntil.Lock()
		_, rested := restingUntil.m["p1"]
		restingUntil.Unlock()
		if rested {
			t.Fatalf("p1 was unexpectedly rested after stream-only 400")
		}
	})

	t.Run("default provider upgrades Chinese stream-only 400 to streamed", func(t *testing.T) {
		reset(t)
		var wholeCalls, streamCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !gjson.GetBytes(b, "stream").Bool() {
				wholeCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"该供应商不支持非流式请求","type":"invalid_request_error"}}`)
				return
			}
			streamCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"upgraded-ok\"}}]}\n\ndata: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}))
		defer srv.Close()

		if err := provider.Save(provider.Provider{
			ID: "p1", Name: "StreamOnly", Chat: srv.URL + "/v1", Key: "k1", Models: []string{"gpt-6.3-astra"},
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postTo(t, s, "/v1/chat/completions", `{"model":"p1/gpt-6.3-astra","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || !strings.Contains(body, "upgraded-ok") {
			t.Fatalf("upgrade non-stream: %d %s", code, body)
		}
		if wholeCalls.Load() != 1 || streamCalls.Load() != 1 {
			t.Fatalf("expected 1 whole + 1 stream, got %d and %d", wholeCalls.Load(), streamCalls.Load())
		}
	})
}
