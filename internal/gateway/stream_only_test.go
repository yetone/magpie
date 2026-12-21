package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// #10980 (okerivy): a provider declared StreamOnly (stream=only) rejects
// non-streaming requests with a generic wrapped 400 that stream-required
// wording matching cannot recognize. Magpie must proactively send stream:true
// upstream and gather the SSE back into a complete JSON body across Chat,
// Responses, Anthropic, Gemini, and cross-protocol translations, while
// letting already-streaming requests pass straight through.
func TestStreamOnlyUpgradesNonStreaming(t *testing.T) {
	reset := func(t *testing.T) {
		t.Helper()
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Setenv("XDG_CACHE_HOME", t.TempDir())
	}

	t.Run("chat non-streaming upgraded proactively and streaming passed through", func(t *testing.T) {
		reset(t)
		var wholeCalls, streamCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !gjson.GetBytes(b, "stream").Bool() {
				wholeCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"请求被拒绝","type":"upstream_error"}}`)
				return
			}
			streamCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello \"}}]}\n\n"+
				"data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"world\"},\"finish_reason\":\"stop\"}]}\n\n"+
				"data: [DONE]\n\n")
		}))
		defer srv.Close()

		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "k1",
			Models: []string{"m1"}, StreamOnly: true,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()

		// Non-streaming client request -> upstream gets stream:true, client gets JSON.
		code, body := postTo(t, s, "/v1/chat/completions", `{"model":"relay/m1","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || gjson.Get(body, "choices.0.message.content").String() != "hello world" {
			t.Fatalf("chat stream=false: %d %s", code, body)
		}
		if wholeCalls.Load() != 0 || streamCalls.Load() != 1 {
			t.Fatalf("chat stream=false calls: whole=%d stream=%d, want 0 and 1", wholeCalls.Load(), streamCalls.Load())
		}

		// Streaming client request -> passes straight through streaming.
		code, body = postTo(t, s, "/v1/chat/completions", `{"model":"relay/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || !strings.Contains(body, "data:") || !strings.Contains(body, "hello ") {
			t.Fatalf("chat stream=true: %d %s", code, body)
		}
		if wholeCalls.Load() != 0 || streamCalls.Load() != 2 {
			t.Fatalf("chat stream=true calls: whole=%d stream=%d, want 0 and 2", wholeCalls.Load(), streamCalls.Load())
		}

		// Cross-protocol (Anthropic non-streaming -> custom Chat relay with StreamOnly)
		// must NOT fall into wholeAsAsked.
		code, body = postTo(t, s, "/v1/messages", `{"model":"relay/m1","max_tokens":64,"stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || gjson.Get(body, "content.0.text").String() != "hello world" {
			t.Fatalf("anthropic->chat stream=false: %d %s", code, body)
		}
		if wholeCalls.Load() != 0 || streamCalls.Load() != 3 {
			t.Fatalf("anthropic->chat calls: whole=%d stream=%d, want 0 and 3", wholeCalls.Load(), streamCalls.Load())
		}
	})

	t.Run("responses non-streaming upgraded proactively", func(t *testing.T) {
		reset(t)
		var wholeCalls, streamCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !gjson.GetBytes(b, "stream").Bool() {
				wholeCalls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"请求被拒绝"}}`)
				return
			}
			streamCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w,
				"event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_1\",\"output_index\":0,\"content_index\":0,\"delta\":\"resp-ok\"}\n\n"+
					"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\",\"model\":\"m1\",\"output\":[{\"type\":\"message\",\"id\":\"msg_1\",\"role\":\"assistant\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":\"resp-ok\"}]}],\"usage\":{\"input_tokens\":3,\"output_tokens\":2,\"total_tokens\":5}}}\n\n")
		}))
		defer srv.Close()

		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Responses: srv.URL + "/v1", Key: "k1",
			Models: []string{"m1"}, StreamOnly: true,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postTo(t, s, "/v1/responses", `{"model":"relay/m1","stream":false,"input":"hi"}`)
		if code != http.StatusOK || !strings.Contains(body, "resp-ok") {
			t.Fatalf("responses stream=false: %d %s", code, body)
		}
		if wholeCalls.Load() != 0 || streamCalls.Load() != 1 {
			t.Fatalf("responses calls: whole=%d stream=%d, want 0 and 1", wholeCalls.Load(), streamCalls.Load())
		}
	})

	t.Run("anthropic non-streaming upgraded proactively", func(t *testing.T) {
		reset(t)
		var wholeCalls, streamCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if !gjson.GetBytes(b, "stream").Bool() {
				wholeCalls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"请求被拒绝"}}`)
				return
			}
			streamCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w,
				"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"m1\",\"content\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":0}}}\n\n"+
					"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
					"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"anth-ok\"}}\n\n"+
					"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
					"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n"+
					"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		}))
		defer srv.Close()

		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Anthropic: srv.URL, Key: "k1",
			Models: []string{"m1"}, StreamOnly: true,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postTo(t, s, "/v1/messages", `{"model":"relay/m1","max_tokens":64,"stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		if code != http.StatusOK || gjson.Get(body, "content.0.text").String() != "anth-ok" {
			t.Fatalf("anthropic stream=false: %d %s", code, body)
		}
		if wholeCalls.Load() != 0 || streamCalls.Load() != 1 {
			t.Fatalf("anthropic calls: whole=%d stream=%d, want 0 and 1", wholeCalls.Load(), streamCalls.Load())
		}
	})

	t.Run("gemini generateContent upgraded proactively to streamGenerateContent", func(t *testing.T) {
		reset(t)
		var wholeCalls, streamCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
				wholeCalls.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"请求被拒绝"}}`)
				return
			}
			streamCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"gem-ok\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":2,\"totalTokenCount\":5}}\n\n")
		}))
		defer srv.Close()

		if err := provider.Save(provider.Provider{
			ID: "relay", Name: "Relay", Gemini: srv.URL + "/v1beta", Key: "k1",
			Models: []string{"gemini-3-flash"}, StreamOnly: true,
		}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postTo(t, s, "/v1beta/models/relay/gemini-3-flash:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
		if code != http.StatusOK || gjson.Get(body, "candidates.0.content.parts.0.text").String() != "gem-ok" {
			t.Fatalf("gemini generateContent: %d %s", code, body)
		}
		if wholeCalls.Load() != 0 || streamCalls.Load() != 1 {
			t.Fatalf("gemini calls: whole=%d stream=%d, want 0 and 1", wholeCalls.Load(), streamCalls.Load())
		}
	})

	t.Run("StreamOff wins over StreamOnly and accounts ignore StreamOnly", func(t *testing.T) {
		both := provider.Provider{ID: "r", Name: "R", Key: "k", Chat: "https://x/v1", StreamOff: true, StreamOnly: true}
		if !both.AsksWhole() || both.AsksStreamOnly() {
			t.Fatalf("both set: AsksWhole=%v AsksStreamOnly=%v", both.AsksWhole(), both.AsksStreamOnly())
		}
		acct := provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{}, Chat: "https://x/v1", StreamOnly: true}
		if acct.AsksStreamOnly() {
			t.Fatalf("account should never report AsksStreamOnly")
		}
	})
}
