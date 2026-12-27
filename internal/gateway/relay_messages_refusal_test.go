package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// ccodesNoMessages is ccodes.dev's 403 to /v1/messages for a model its
// key's group serves on Chat alone, as sent for glm-5.3 on 12-27 (the
// request id left out).
const ccodesNoMessages = `{"error":{"classification":"client","message":"当前模型在这个分组不支持 /v1/messages；请改用 /v1/chat/completions","type":"endpoint_not_supported"}}`

// ccodesNotInGroup is its 403 for a model the key's group lacks on every
// API: about the model, so no other API is asked.
const ccodesNotInGroup = `{"error":{"classification":"client","message":"这把密钥配置的分组无法调用该模型，请检查密钥的分组配置或重新创建密钥","type":"model_not_in_group"}}`

// A Messages client's model that such a relay serves on Chat alone is
// answered from there, never asked on Responses (which answers ccodes.dev's
// glm-5.3 with a 503), and later turns go to Chat at once. Another model
// of the relay stays on Messages.
func TestRelayServingAModelOnChatAloneAnswersMessages(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var mu sync.Mutex
	calls := map[string]int{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		glm := strings.Contains(string(b), "glm-5.3")
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		switch {
		case r.URL.Path == "/v1/messages" && glm:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, ccodesNoMessages)
		case r.URL.Path == "/v1/messages":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"m1","type":"message","role":"assistant","model":"claude-opus-5-6","content":[{"type":"text","text":"messages ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
		case r.URL.Path == "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"id":"c1","model":"glm-5.3","choices":[{"delta":{"role":"assistant","content":"chat ok"}}]}`,
				`data: {"id":"c1","choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`,
				`data: [DONE]`))
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"glm-5.3", "claude-opus-5-6"},
		Chat: up.URL + "/v1", Responses: up.URL + "/v1", Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	handler := New().Handler()
	ask := func(model, want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"relay/`+model+`","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("%s: status %d: %s", model, rec.Code, rec.Body.String())
		}
	}
	ask("glm-5.3", "chat ok")
	ask("glm-5.3", "chat ok")
	ask("claude-opus-5-6", "messages ok")
	mu.Lock()
	defer mu.Unlock()
	if calls["/v1/messages"] != 2 || calls["/v1/chat/completions"] != 2 || calls["/v1/responses"] != 0 {
		t.Fatalf("Messages, Chat, Responses asked %d, %d, %d times, want 2, 2, 0", calls["/v1/messages"], calls["/v1/chat/completions"], calls["/v1/responses"])
	}
}
