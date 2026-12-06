package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The report gives the text and final delta, rather than a captured stream
// (#6595, roeseth). The remaining frames use the Messages SSE wire shape
func stopSequenceStream(reason, sequence string) string {
	return sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_stop","type":"message","role":"assistant","model":"claude-opus-4.8","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":12,"output_tokens":0}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"one two "}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":`+reason+`,"stop_sequence":`+sequence+`},"usage":{"output_tokens":3}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`,
	)
}

// stopSequenceAttempt enters the same attempt/translate path as a stream-only
// plugin account, with its fetch replaced by an in-memory HTTP transport
func stopSequenceAttempt(t *testing.T, from provider.Protocol, body, upstream string) string {
	t.Helper()
	p := provider.PluginForTest("bedrock-profile", "bedrock-profile")
	p.Name, p.Anthropic, p.Models = "Bedrock profile", "https://stop-sequence.invalid", []string{"claude-opus-4.8"}
	p.Account.Stream = true
	s := New()
	calls := 0
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "stop-sequence.invalid" || r.URL.Path != "/v1/messages" {
			t.Fatalf("unexpected upstream: %s", r.URL)
		}
		asked, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var request struct {
			Stream bool     `json:"stream"`
			Stop   []string `json:"stop_sequences"`
		}
		if err := json.Unmarshal(asked, &request); err != nil || !request.Stream {
			t.Fatalf("upstream was not streamed: %s (%v)", asked, err)
		}
		if len(request.Stop) != 1 || request.Stop[0] != "STOP" {
			t.Fatalf("client stop sequence was lost: %s", asked)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(upstream)), Request: r}, nil
	})
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	var call Call
	code, msg := s.attempt(w, r, from, p, "claude-opus-4.8", []byte(body), &call)
	if code != http.StatusOK || msg != "" || calls != 1 {
		t.Fatalf("attempt: status %d, error %q, calls %d, body %s", code, msg, calls, w.Body.String())
	}
	return w.Body.String()
}

func TestPluginMessagesPreservesStopFields(t *testing.T) {
	for _, tc := range []struct {
		name, reason, sequence string
	}{
		{"stop sequence", `"stop_sequence"`, `"STOP"`},
		{"empty stop sequence", `"stop_sequence"`, `""`},
		{"null stop sequence", `"stop_sequence"`, `null`},
		{"end turn", `"end_turn"`, `null`},
		{"token limit", `"max_tokens"`, `null`},
		{"context limit", `"model_context_window_exceeded"`, `null`},
		{"tool use", `"tool_use"`, `null`},
		{"refusal", `"refusal"`, `null`},
		{"paused turn", `"pause_turn"`, `null`},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				body := fmt.Sprintf(`{"model":"bedrock-profile/claude-opus-4.8","max_tokens":1024,"stream":%t,"stop_sequences":["STOP"],"messages":[{"role":"user","content":"Repeat exactly, with nothing else: one two STOP three"}]}`, stream)
				out := stopSequenceAttempt(t, provider.Anthropic, body, stopSequenceStream(tc.reason, tc.sequence))
				var stop map[string]json.RawMessage
				if stream {
					for _, ev := range events(out) {
						if ev["type"] == "message_delta" {
							data, _ := json.Marshal(ev["delta"])
							json.Unmarshal(data, &stop)
						}
					}
				} else if err := json.Unmarshal([]byte(out), &stop); err != nil {
					t.Fatalf("buffered reply is not JSON: %s (%v)", out, err)
				}
				if string(stop["stop_reason"]) != tc.reason || string(stop["stop_sequence"]) != tc.sequence {
					t.Errorf("stop fields = %s / %s, want %s / %s: %s", stop["stop_reason"], stop["stop_sequence"], tc.reason, tc.sequence, out)
				}
				if !strings.Contains(out, "one two ") {
					t.Errorf("reply text was lost: %s", out)
				}
			})
		}
	}
}

func TestAnthropicStopSequenceKeepsOtherProtocolsNative(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			body := fmt.Sprintf(`{"model":"bedrock-profile/claude-opus-4.8","stream":%t,"stop":["STOP"],"messages":[{"role":"user","content":"Repeat exactly, with nothing else: one two STOP three"}]}`, stream)
			out := stopSequenceAttempt(t, provider.Chat, body, stopSequenceStream(`"stop_sequence"`, `"STOP"`))
			if !strings.Contains(out, `"finish_reason":"stop"`) || !strings.Contains(out, "one two ") {
				t.Errorf("chat reply lost its native finish or text: %s", out)
			}
			if strings.Contains(out, "stop_sequence") || strings.Contains(out, "end_turn") {
				t.Errorf("Anthropic stop fields leaked to chat: %s", out)
			}
		})
	}
}

func TestTranslatedMessagesRetainsStopSequence(t *testing.T) {
	stream := stopSequenceStream(`"stop_sequence"`, `"STOP"`)
	var lines []string
	if err := readSSE(strings.NewReader(stream), func(_, data string) error {
		lines = append(lines, data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range translateStream(t, provider.Anthropic, provider.Anthropic, lines...) {
		if ev["type"] == "message_delta" {
			delta := ev["delta"].(map[string]any)
			if delta["stop_reason"] != "stop_sequence" || delta["stop_sequence"] != "STOP" {
				t.Fatalf("translated stream stop = %v", delta)
			}
			return
		}
	}
	t.Fatal("translated stream has no message_delta")
}

func TestMessagesStopMetadataFollowsCurrentStop(t *testing.T) {
	for _, tc := range []struct {
		name, after, want string
	}{
		{"later stop", `{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null}}`, "end_turn"},
		{"tool call", `{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}}`, "tool_use"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := translateWhole(t, provider.Anthropic, provider.Anthropic,
				`{"type":"message_delta","delta":{"stop_reason":"stop_sequence","stop_sequence":"STOP"}}`, tc.after)
			if out["stop_reason"] != tc.want || out["stop_sequence"] != nil {
				t.Fatalf("current stop kept stale sequence metadata: %v", out)
			}
		})
	}
}

func TestMessagesStopMappingWithoutAnthropicMetadata(t *testing.T) {
	for _, tc := range []struct {
		finish, want string
	}{
		{"stop", "end_turn"},
		{"length", "max_tokens"},
		{"tool_calls", "tool_use"},
		{"content_filter", "refusal"},
	} {
		t.Run(tc.finish, func(t *testing.T) {
			out := translateWhole(t, provider.Chat, provider.Anthropic,
				`{"id":"c1","choices":[{"delta":{"content":"one two "},"finish_reason":"`+tc.finish+`"}]}`)
			if out["stop_reason"] != tc.want || out["stop_sequence"] != nil {
				t.Fatalf("Chat stop was not mapped to Messages: %v", out)
			}
		})
	}
	// Anthropic-shaped relays sometimes use Chat finish reasons; keep the
	// compatibility mapping instead of telling a Messages client those names
	for _, reason := range []string{"length", "tool_calls", "function_call", "content_filter"} {
		t.Run("relay/"+reason, func(t *testing.T) {
			want := map[string]string{"length": "max_tokens", "tool_calls": "tool_use", "function_call": "tool_use", "content_filter": "refusal"}[reason]
			out := translateWhole(t, provider.Anthropic, provider.Anthropic,
				`{"type":"message_delta","delta":{"stop_reason":"`+reason+`","stop_sequence":null}}`)
			if out["stop_reason"] != want || out["stop_sequence"] != nil {
				t.Fatalf("relay stop was not mapped to Messages: %v", out)
			}
		})
	}
}
