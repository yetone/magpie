package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A call Codex makes beside the conversation, on a small model of its own
// choosing, is recorded with what it was for: the Masking page showed
// "codex → OpenAI gpt-6-luna" and nothing else, and was read as the
// conversation having been moved to that model (#12181). A turn of the
// conversation has no such word, on either way a request goes out.
func TestMaskedRecordKeepsWhatTheCallWasFor(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "small", Name: "Small", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{"Bluefin"}}); err != nil {
		t.Fatal(err)
	}
	chatgpt(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/compact") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"output":[]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":9,"output_tokens":2}}}`))
	})
	codexChatGPTAuth(t, "me@example.com")
	s := New()
	for _, c := range []struct {
		name, path, body string
		head             [2]string
		want             string
	}{
		{"own sign-in, a turn", CodexPath + "/responses", `{"model":"gpt-5.5","stream":true,"input":"ship Bluefin"}`, [2]string{"x-codex-turn-metadata", `{"thread_source":"user"}`}, ""},
		{"own sign-in, a title", CodexPath + "/responses", `{"model":"gpt-5.5","stream":true,"input":"name Bluefin"}`, [2]string{"x-codex-turn-metadata", `{"thread_source":"thread_title"}`}, "thread_title"},
		{"own sign-in, no route of its own", CodexPath + "/responses/compact", `{"model":"gpt-5.5","input":"fold Bluefin"}`, [2]string{"x-openai-subagent", "compact"}, "compact"},
		{"a provider, a turn", "/v1/chat/completions", `{"model":"small/m1","messages":[{"role":"user","content":"ship Bluefin"}]}`, [2]string{"User-Agent", "codex_cli_rs/0.50.0"}, ""},
		{"a provider, a review", "/v1/chat/completions", `{"model":"small/m1","messages":[{"role":"user","content":"review Bluefin"}]}`, [2]string{"x-openai-subagent", "review"}, "review"},
	} {
		t.Run(c.name, func(t *testing.T) {
			last := int64(0)
			if rs, _ := maskrec.List(0, 1, maskrec.Filter{}); len(rs) == 1 {
				last = rs[0].Key
			}
			req := httptest.NewRequest("POST", c.path, strings.NewReader(c.body))
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set(c.head[0], c.head[1])
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			rs, _ := maskrec.List(0, 1, maskrec.Filter{})
			if len(rs) != 1 || rs[0].Key == last {
				t.Fatalf("nothing recorded: %+v", rs)
			}
			if rs[0].Kind != c.want {
				t.Errorf("the record says it was for %q, want %q", rs[0].Kind, c.want)
			}
		})
	}
}
