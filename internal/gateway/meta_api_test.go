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

// metaAPI plays Meta's Model API at api.meta.ai (dev.meta.ai/docs, read
// 12-06): a Bearer key, the Responses API at /v1/responses, Chat
// Completions at /v1/chat/completions. Its /v1/messages turns away a
// top-level field it doesn't know with a 400, as the docs say, which is
// why the preset sends Claude Code's requests elsewhere.
type metaAPI struct {
	mu    sync.Mutex
	paths []string
	model []string
	auth  []string
}

func (m *metaAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var v struct {
		Model string `json:"model"`
	}
	json.Unmarshal(body, &v)
	m.mu.Lock()
	m.paths, m.model, m.auth = append(m.paths, r.URL.Path), append(m.model, v.Model), append(m.auth, r.Header.Get("Authorization"))
	m.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer LLM_fixture" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Invalid API key","type":"authentication_error"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	switch r.URL.Path {
	case "/v1/responses":
		io.WriteString(w, sse(
			`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"resp_1","model":"`+v.Model+`","status":"in_progress","output":[]}}`,
			`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","item_id":"m1","output_index":0,"content_index":0,"delta":"from muse"}`,
			`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"resp_1","model":"`+v.Model+`","status":"completed","output":[{"type":"message","id":"m1","role":"assistant","content":[{"type":"output_text","text":"from muse"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}}`))
	case "/v1/chat/completions":
		io.WriteString(w, sse(
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"from muse"}}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`,
			`data: [DONE]`))
	case "/v1/messages":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Unknown field: context_management"}}`)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":{"message":"no such route"}}`)
	}
}

// Meta's Model API (X, onezion12344): with the preset's key, Codex's
// Responses request reaches its /v1/responses as it came, a chat client
// its /v1/chat/completions, and Claude Code's messages are translated to
// one of those, never sent to its strict /v1/messages.
func TestMetaModelAPIRoutes(t *testing.T) {
	fresh(t)
	up := &metaAPI{}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	p, err := provider.FromPreset("meta")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://api.meta.ai/v1" || p.Responses != "https://api.meta.ai/v1" || p.Anthropic != "" {
		t.Fatalf("preset's endpoints %q %q %q", p.Chat, p.Responses, p.Anthropic)
	}
	p.Key = "LLM_fixture"
	p.Chat, p.Responses = srv.URL+"/v1", srv.URL+"/v1"
	p.Models = []string{"muse-spark-1.3"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	const m = "meta/muse-spark-1.3"
	for _, c := range []struct {
		path, body string
		upstream   []string
	}{
		{"/v1/responses", `{"model":"` + m + `","input":"hi","stream":true}`, []string{"/v1/responses"}},
		{"/v1/chat/completions", `{"model":"` + m + `","messages":[{"role":"user","content":"hi"}],"stream":true}`, []string{"/v1/chat/completions"}},
		{"/v1/messages", `{"model":"` + m + `","max_tokens":20,"messages":[{"role":"user","content":"hi"}],"stream":true}`, []string{"/v1/responses", "/v1/chat/completions"}},
	} {
		up.mu.Lock()
		up.paths, up.model, up.auth = nil, nil, nil
		up.mu.Unlock()
		code, body := post(t, c.path, c.body)
		if code != 200 || !strings.Contains(body, "from muse") {
			t.Fatalf("%s: status %d: %s", c.path, code, body)
		}
		up.mu.Lock()
		paths, models, auth := up.paths, up.model, up.auth
		up.mu.Unlock()
		ok := len(paths) == 1
		if ok {
			ok = false
			for _, u := range c.upstream {
				ok = ok || paths[0] == u
			}
		}
		if !ok || models[0] != "muse-spark-1.3" || auth[0] != "Bearer LLM_fixture" {
			t.Fatalf("%s asked upstream at %v %v %v, want one of %v", c.path, paths, models, auth, c.upstream)
		}
		t.Logf("%s went to %s", c.path, paths[0])
	}
}
