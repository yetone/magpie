package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// OpenCode Zen and Go are asked for a DeepSeek model's reply length with
// max_completion_tokens, as OpenCode 2.4.4 asks every model there
// (openai-chat.ts detectMaxTokensField: max_tokens only for DeepSeek's
// own provider and deepseek.com). magpie's DeepSeek rename
// (deepseekTokenField) took the body openCodeChatBody had shaped as
// OpenCode's and sent max_tokens: the one body field that differed from
// OpenCode's in a recorded side-by-side of deepseek-v4.1-flash-free on
// 2026-12-04 (both served 200, so it was not what Zen refused). DeepSeek's
// own API still gets max_tokens, the field it reads (#2355).
func TestOpenCodeDeepSeekKeepsMaxCompletionTokens(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ds, err := provider.FromPreset("deepseek")
	if err != nil {
		t.Fatal(err)
	}
	ds.Key = "fixture-key"
	ds.Models = []string{"deepseek-flash"}
	for _, p := range []provider.Provider{
		{ID: "zen", Name: "Zen", Key: "public", Chat: "https://opencode.ai/zen/v1", Models: []string{"deepseek-v4.1-flash-free"}},
		{ID: "go", Name: "Go", Key: "fixture-go-key", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"deepseek-v4.1-flash"}},
		ds,
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	var sent map[string]any
	var host string
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		sent = nil
		_ = json.Unmarshal(provider.OpenCodePlain(r.Header, b), &sent)
		host = r.URL.Host
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(chatSSE("hi", "", "")))}, nil
	})}
	for _, c := range []struct {
		name, model, fields, host string
		maxTokens, maxCompl       any
	}{
		// Zen's free model, shaped as OpenCode's: its output limit,
		// under OpenCode's name for it
		{"zen free", "zen/deepseek-v4.1-flash-free", ``, "opencode.ai", nil, "set"},
		{"zen free, client's limit", "zen/deepseek-v4.1-flash-free", `"max_completion_tokens":64,`, "opencode.ai", nil, "set"},
		// Go's paid DeepSeek: the client's field goes as it came
		{"go", "go/deepseek-v4.1-flash", `"max_completion_tokens":64,`, "opencode.ai", nil, float64(64)},
		// DeepSeek's own API: renamed, as before
		{"deepseek direct", "deepseek/deepseek-flash", `"max_completion_tokens":64,`, "api.deepseek.com", float64(64), nil},
	} {
		sent, host = nil, ""
		body := `{"model":"` + c.model + `","stream":true,` + c.fields + `"messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || sent == nil {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if host != c.host {
			t.Fatalf("%s: sent to %s, want %s", c.name, host, c.host)
		}
		compl := sent["max_completion_tokens"]
		if c.maxCompl == "set" {
			if n, _ := compl.(float64); n <= 0 {
				t.Fatalf("%s: no max_completion_tokens: %v", c.name, sent)
			}
		} else if compl != c.maxCompl {
			t.Fatalf("%s: max_completion_tokens %v, want %v: %v", c.name, compl, c.maxCompl, sent)
		}
		if sent["max_tokens"] != c.maxTokens {
			t.Fatalf("%s: max_tokens %v, want %v: %v", c.name, sent["max_tokens"], c.maxTokens, sent)
		}
	}
}
