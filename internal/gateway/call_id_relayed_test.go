package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// relayedCallID is a call id of 88 characters, the length AllenLiu's LiteLLM
// turned away, made by another model of the group.
const relayedCallID = "toolu_vrtx_0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-0123456789abcd"

// liteLLM plays a LiteLLM proxy asked on Chat or Messages whose model is
// OpenAI's: it asks OpenAI on Responses, which holds a call's id to 64
// characters, and passes the refusal back in its own words, as AllenLiu
// pasted it.
type liteLLM struct {
	mu    sync.Mutex
	asked [][]string // each request's call ids, in order
}

func (u *liteLLM) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var q struct {
		Stream   bool `json:"stream"`
		Messages []struct {
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"tool_call_id"`
			ToolCalls  []struct {
				ID string `json:"id"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	json.Unmarshal(body, &q)
	var ids []string
	for _, m := range q.Messages {
		for _, c := range m.ToolCalls {
			ids = append(ids, c.ID)
		}
		if m.ToolCallID != "" {
			ids = append(ids, m.ToolCallID)
		}
		var blocks []struct {
			Type      string `json:"type"`
			ID        string `json:"id"`
			ToolUseID string `json:"tool_use_id"`
		}
		json.Unmarshal(m.Content, &blocks)
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				ids = append(ids, b.ID)
			case "tool_result":
				ids = append(ids, b.ToolUseID)
			}
		}
	}
	u.mu.Lock()
	u.asked = append(u.asked, ids)
	u.mu.Unlock()
	for i, id := range ids {
		if len(id) > 64 {
			inner := `{"error":{"code":"string_above_max_length","message":"Invalid 'input[` + mustString(int64(i)) + `].call_id': string too long. Expected a string with maximum length 64, but got a string with length ` + mustString(int64(len(id))) + ` instead.","param":"input[` + mustString(int64(i)) + `].call_id","type":"invalid_request_error"}}`
			out, _ := json.Marshal(map[string]any{"error": map[string]any{"message": "litellm.BadRequestError: OpenAIException - " + inner, "type": nil, "param": nil, "code": "400"}})
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			w.Write(out)
			return
		}
	}
	messages := strings.HasSuffix(r.URL.Path, "/messages")
	if !q.Stream {
		w.Header().Set("Content-Type", "application/json")
		if messages {
			io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"gpt-6.1","content":[{"type":"text","text":"DONE"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":1}}`)
			return
		}
		io.WriteString(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"DONE"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if messages {
		io.WriteString(w, sse(
			`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"gpt-6.1","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"DONE"}}`,
			`data: {"type":"content_block_stop","index":0}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`data: {"type":"message_stop"}`))
		return
	}
	io.WriteString(w, sse(
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"DONE"}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`))
}

func (u *liteLLM) sent() [][]string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([][]string(nil), u.asked...)
}

// AllenLiu on Discord: a routing group with several models, one of them
// behind LiteLLM, and every turn turned away once the group had moved to
// it, over the id of a call another model had made. LiteLLM is asked on
// Chat (or on Messages) with the body relayed as the agent wrote it, and
// asks OpenAI on Responses itself, so the refusal names an input item
// although no input was sent. The turn is asked once more with the call
// and its result bound alike, and from then on bound at once.
func TestRelayThatAsksResponsesLearnsCallIDLimit(t *testing.T) {
	bodies := map[provider.Protocol]string{
		provider.Chat: `{"model":"MODEL","stream":STREAM,"messages":[
			{"role":"user","content":"list the files"},
			{"role":"assistant","content":null,"tool_calls":[{"id":"CALL","type":"function","function":{"name":"shell","arguments":"{\"cmd\":\"ls\"}"}}]},
			{"role":"tool","tool_call_id":"CALL","content":"main.go"}]}`,
		provider.Anthropic: `{"model":"MODEL","max_tokens":1024,"stream":STREAM,"messages":[
			{"role":"user","content":"list the files"},
			{"role":"assistant","content":[{"type":"tool_use","id":"CALL","name":"Bash","input":{"command":"ls"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"CALL","content":"main.go"}]}]}`,
		provider.Responses: `{"model":"MODEL","stream":STREAM,"input":[
			{"type":"message","role":"user","content":[{"type":"input_text","text":"list the files"}]},
			{"type":"function_call","call_id":"CALL","name":"shell","arguments":"{\"cmd\":\"ls\"}"},
			{"type":"function_call_output","call_id":"CALL","output":"main.go"}]}`,
	}
	paths := map[provider.Protocol]string{provider.Chat: "/v1/chat/completions", provider.Anthropic: "/v1/messages", provider.Responses: "/v1/responses"}
	for _, c := range []struct {
		name         string
		client, asks provider.Protocol
	}{
		{"chat relayed", provider.Chat, provider.Chat},
		{"messages relayed", provider.Anthropic, provider.Anthropic},
		{"chat built as messages", provider.Chat, provider.Anthropic},
		{"responses built as messages", provider.Responses, provider.Anthropic},
	} {
		for _, stream := range []string{"true", "false"} {
			t.Run(c.name+" stream "+stream, func(t *testing.T) {
				fresh(t)
				up := &liteLLM{}
				server := httptest.NewServer(up)
				t.Cleanup(server.Close)
				p := provider.Provider{ID: "lite", Name: "LiteLLM", Key: "k", Models: []string{"gpt-6.1"}}
				if c.asks == provider.Chat {
					p.Chat = server.URL + "/v1"
				} else {
					p.Anthropic = server.URL
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				gateway := New()
				turn := func(call string) {
					t.Helper()
					body := strings.NewReplacer("MODEL", "lite/gpt-6.1", "STREAM", stream, "CALL", call).Replace(bodies[c.client])
					rec := httptest.NewRecorder()
					gateway.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, paths[c.client], strings.NewReader(body)))
					if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DONE") {
						t.Fatalf("%d %s", rec.Code, rec.Body.String())
					}
				}
				turn(relayedCallID)
				turn(relayedCallID)
				turn("call_short")
				asked := up.sent()
				if len(asked) != 4 {
					t.Fatalf("asked %d times, want the first turn twice and the others once: %q", len(asked), asked)
				}
				want := provider.BoundCallID(relayedCallID)
				for i, id := range []string{relayedCallID, want, want, "call_short"} {
					if len(asked[i]) != 2 || asked[i][0] != id || asked[i][1] != id {
						t.Errorf("request %d went with ids %q, want %q for the call and its result", i, asked[i], id)
					}
				}
			})
		}
	}
}

// A refusal over a call's id with no long id in the request changes
// nothing: it goes back to the agent, asked once.
func TestCallIDRefusalWithNoLongIDGoesBack(t *testing.T) {
	body := []byte(`{"messages":[{"role":"tool","tool_call_id":"call_1","content":"` + strings.Repeat("x", 200) + `"}],"note":"\"id\":\"` + strings.Repeat("y", 80) + `\""}`)
	for _, proto := range []provider.Protocol{provider.Chat, provider.Anthropic, provider.Gemini} {
		if got := checkedIDs(proto, body); string(got) != string(body) {
			t.Errorf("%s: a request with no long call id was changed: %s", proto, got)
		}
	}
}
