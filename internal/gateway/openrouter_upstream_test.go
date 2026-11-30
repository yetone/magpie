package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// weir2009 on X: with OpenRouter as the provider, some models should go to
// one provider of OpenRouter's. The upstream picked in a model's Model
// settings goes to openrouter.ai as provider {order: [slug],
// allow_fallbacks: false} on every API (Chat, Messages, Responses), relayed
// or translated, streamed or whole, and as a routing group's member; after
// everything the client sent. The provider's other models, a client's own
// provider field, a count of tokens and another vendor's request (even one
// with a pick written into the settings by hand) go as they came.
func TestOpenRouterUpstreamSentForItsModel(t *testing.T) {
	fresh(t)
	or, err := provider.FromPreset("openrouter")
	if err != nil {
		t.Fatal(err)
	}
	or.ID, or.Key, or.Models = "openrouter", "sk-or-v1-test", []string{"deepseek/deepseek-chat-v3.1", "openai/gpt-5"}
	// one added by its address, Responses only
	orr := provider.Provider{ID: "orr", Name: "OpenRouter Responses", Key: "sk-or-v1-test2",
		Responses: "https://openrouter.ai/api/v1", Models: []string{"deepseek/deepseek-chat-v3.1"}}
	other := provider.Provider{ID: "other", Name: "Other", Key: "sk-other",
		Chat: "https://relay.example.com/v1", Models: []string{"deepseek/deepseek-chat-v3.1"}}
	for _, p := range []provider.Provider{or, orr, other} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetModelUpstream("openrouter/deepseek/deepseek-chat-v3.1", "DeepInfra/fp4"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelUpstream("orr/deepseek/deepseek-chat-v3.1", "siliconflow/fp8"); err != nil {
		t.Fatal(err)
	}
	// another vendor's model takes none from the editor, and one written
	// by hand is not sent
	if err := provider.SetModelUpstream("other/deepseek/deepseek-chat-v3.1", "deepinfra"); err == nil {
		t.Error("a model of a provider not at openrouter.ai was given an upstream")
	}
	s0 := settings.Load()
	s0.ModelUpstreams["other/deepseek/deepseek-chat-v3.1"] = "deepinfra"
	if err := settings.Save(s0); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "DS", Members: []string{"openrouter/deepseek/deepseek-chat-v3.1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Elsewhere", Members: []string{"other/deepseek/deepseek-chat-v3.1"}}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var sent []string // host, path and body of each request
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, r.URL.Host+r.URL.Path+" "+string(b))
		mu.Unlock()
		stream := gjson.GetBytes(b, "stream").Bool()
		ct, reply := "application/json", rhChatJSON
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages") && stream:
			ct, reply = "text/event-stream", rhAnthropicSSE
		case strings.HasSuffix(r.URL.Path, "/messages"):
			reply = rhAnthropicJSON
		case strings.HasSuffix(r.URL.Path, "/responses"):
			reply = `{"id":"resp_1","object":"response","status":"completed","model":"m","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"hello","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`
		case stream:
			ct, reply = "text/event-stream", rhChatSSE
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
	})}
	ask := func(path, body string) []string {
		t.Helper()
		mu.Lock()
		sent = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s %s: %d %s", path, body, rec.Code, rec.Body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(sent) == 0 {
			t.Fatalf("%s %s: nothing was sent", path, body)
		}
		return append([]string(nil), sent...)
	}
	const pinned = `{"order":["deepinfra/fp4"],"allow_fallbacks":false}`
	pinOf := func(req string) string {
		_, body, _ := strings.Cut(req, " ")
		return gjson.Get(body, "provider").Raw
	}
	const ds = "openrouter/deepseek/deepseek-chat-v3.1"
	for _, c := range []struct{ name, path, body, at string }{
		{"chat", "/v1/chat/completions", `{"model":"` + ds + `","messages":[{"role":"user","content":"hi"}]}`, "/chat/completions"},
		{"chat stream", "/v1/chat/completions", `{"model":"` + ds + `","stream":true,"messages":[{"role":"user","content":"hi"}]}`, "/chat/completions"},
		{"messages", "/v1/messages", `{"model":"` + ds + `","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`, ""},
		{"messages stream", "/v1/messages", `{"model":"` + ds + `","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, ""},
		{"responses", "/v1/responses", `{"model":"` + ds + `","input":"hi","stream":false}`, ""},
		{"group member", "/v1/chat/completions", `{"model":"group/ds","messages":[{"role":"user","content":"hi"}]}`, "/chat/completions"},
	} {
		got := ask(c.path, c.body)
		last := got[len(got)-1]
		if !strings.HasPrefix(last, "openrouter.ai/") || !strings.Contains(last, c.at) {
			t.Errorf("%s: sent to %s", c.name, last)
			continue
		}
		if p := pinOf(last); p != pinned {
			t.Errorf("%s: provider %s, want %s (sent %s)", c.name, p, pinned, last)
		}
		// after everything the client sent: the body's start is the
		// same, for a prompt cache keyed on it
		if !strings.HasSuffix(strings.TrimSpace(last), `"provider":`+pinned+`}`) {
			t.Errorf("%s: provider is not the body's last field: %s", c.name, last)
		}
	}
	// Responses, at a provider added by its address
	if got := ask("/v1/responses", `{"model":"orr/deepseek/deepseek-chat-v3.1","input":"hi","stream":false}`); !strings.Contains(got[len(got)-1], "/responses ") || pinOf(got[len(got)-1]) != `{"order":["siliconflow/fp8"],"allow_fallbacks":false}` {
		t.Errorf("responses at orr: sent %s", got)
	}
	// the provider's model with no pick
	if got := ask("/v1/chat/completions", `{"model":"openrouter/openai/gpt-5","messages":[{"role":"user","content":"hi"}]}`); pinOf(got[len(got)-1]) != "" {
		t.Errorf("gpt-5 has no pick, sent %s", got)
	}
	// the client's own provider field, kept as sent and alone
	got := ask("/v1/chat/completions", `{"model":"`+ds+`","messages":[{"role":"user","content":"hi"}],"provider":{"only":["novita"]}}`)
	if last := got[len(got)-1]; pinOf(last) != `{"only":["novita"]}` || strings.Count(last, `"provider"`) != 1 {
		t.Errorf("the client's own provider became: %s", last)
	}
	// another vendor's request is unchanged, picked directly or in a group
	for _, m := range []string{"other/deepseek/deepseek-chat-v3.1", "group/elsewhere"} {
		got := ask("/v1/chat/completions", `{"model":"`+m+`","messages":[{"role":"user","content":"hi"}]}`)
		last := got[len(got)-1]
		if !strings.HasPrefix(last, "relay.example.com/") || strings.Contains(last, `"provider"`) {
			t.Errorf("%s: another vendor was sent %s", m, last)
		}
	}
	// a count of tokens carries none
	mu.Lock()
	sent = nil
	mu.Unlock()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages/count_tokens", strings.NewReader(`{"model":"`+ds+`","messages":[{"role":"user","content":"hi"}]}`)))
	mu.Lock()
	for _, req := range sent {
		if strings.Contains(req, `"provider"`) {
			t.Errorf("count_tokens sent %s", req)
		}
	}
	mu.Unlock()
}

// The words people use for OpenRouter's own choice, and slugs as its docs
// spell them; anything else is refused.
func TestCleanUpstream(t *testing.T) {
	for in, want := range map[string]string{"": "", " Auto ": "", "openrouter": "", "off": "", "DeepInfra": "deepinfra", "deepinfra/fp4": "deepinfra/fp4", "google-vertex/global": "google-vertex/global", "z-ai": "z-ai"} {
		if got, err := provider.CleanUpstream(in); err != nil || got != want {
			t.Errorf("CleanUpstream(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"deep infra", "/fp4", "a//b", `x"y`, "a/b/c/d/e", strings.Repeat("a", 81)} {
		if got, err := provider.CleanUpstream(in); err == nil {
			t.Errorf("CleanUpstream(%q) = %q, want an error", in, got)
		}
	}
}
