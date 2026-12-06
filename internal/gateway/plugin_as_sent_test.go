package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Jin's plugin forwards to a relay that checks what Claude Code sends,
// and the relay turned magpie's request away: the plugin got none of
// Claude Code's headers, no ?beta=true, and a body magpie had rewritten
// (keys sorted, cache_control added, stream forced on, empty tools
// dropped). A plugin that sets passthrough on its provider is sent the
// request as Claude Code sent it, and its reply goes back as it came.

// ccAsSentHeaders is a Claude Code 2.1.327 request's headers, its key to
// magpie among them.
var ccAsSentHeaders = map[string]string{
	"anthropic-version": "2023-06-01", "anthropic-beta": "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14",
	"User-Agent": "claude-cli/2.1.327 (external, cli)", "x-app": "cli", "X-Stainless-Lang": "js",
	"X-Stainless-Package-Version": "0.70.0", "X-Stainless-Retry-Count": "0", "x-claude-code-session-id": "s-123",
	"anthropic-dangerous-direct-browser-access": "true", "Accept": "application/json",
	"Authorization": "Bearer magpie", "X-Forwarded-For": "10.0.0.9",
}

type seenAsk struct {
	url  string
	head http.Header
	body string
}

// asSentFake is the fake plugin's provider, its vendor answering with
// reply under ctype, and what the vendor was asked.
func asSentFake(t *testing.T, passthrough bool, ctype, reply string) (string, func() []seenAsk) {
	t.Helper()
	if passthrough {
		t.Setenv("FAKE_PASSTHROUGH", "1")
	}
	var mu sync.Mutex
	var seen []seenAsk
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, seenAsk{r.URL.String(), r.Header.Clone(), string(b)})
		mu.Unlock()
		w.Header().Set("Content-Type", ctype)
		io.WriteString(w, reply)
	}))
	return pid, func() []seenAsk {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenAsk(nil), seen...)
	}
}

func askAsClaudeCode(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec, _ := askAsClaudeCodeOn(t, New(), body)
	return rec
}

func askAsClaudeCodeOn(t *testing.T, s *Server, body string) (*httptest.ResponseRecorder, *Server) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader(body))
	for k, v := range ccAsSentHeaders {
		req.Header.Set(k, v)
	}
	s.Handler().ServeHTTP(rec, req)
	return rec, s
}

const asSentWhole = `{"id":"msg_1","type":"message","role":"assistant","model":"fake-claude","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":7,"output_tokens":1}}`

// claudeCodeBody is a body as Claude Code writes it: its own key order,
// empty tools, no cache_control on the last message.
func claudeCodeBody(model string, stream bool) string {
	s := "false"
	if stream {
		s = "true"
	}
	return `{"model":"` + model + `","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"system":[{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude."}],"tools":[],"metadata":{"user_id":"u1"},"max_tokens":32000,"temperature":1,"stream":` + s + `}`
}

func TestPluginPassthroughSendsTheAgentsRequest(t *testing.T) {
	t.Run("whole", func(t *testing.T) {
		pid, seen := asSentFake(t, true, "application/json", asSentWhole)
		rec := askAsClaudeCode(t, claudeCodeBody(pid+"/fake-claude", false))
		if rec.Code != 200 || rec.Body.String() != strings.Replace(asSentWhole, `"model":"fake-claude"`, `"model":"`+pid+`/fake-claude"`, 1) {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		got := seen()
		if len(got) != 1 {
			t.Fatalf("vendor asked %d times", len(got))
		}
		checkAsSent(t, got[0], claudeCodeBody("fake-claude", false))
	})
	t.Run("streamed", func(t *testing.T) {
		stream := sse(
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":7,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`,
		)
		pid, seen := asSentFake(t, true, "text/event-stream", stream)
		rec, s := askAsClaudeCodeOn(t, New(), claudeCodeBody(pid+"/fake-claude", true))
		// the model named as the agent asked for it, as on every reply
		if rec.Code != 200 || rec.Body.String() != strings.Replace(stream, `"model":"fake-claude"`, `"model":"`+pid+`/fake-claude"`, 1) {
			t.Fatalf("%d %q", rec.Code, rec.Body)
		}
		got := seen()
		if len(got) != 1 {
			t.Fatalf("vendor asked %d times", len(got))
		}
		checkAsSent(t, got[0], claudeCodeBody("fake-claude", true))
		if calls := s.Recent(); len(calls) == 0 || calls[0].Usage.Input != 7 || calls[0].Usage.Output != 1 {
			t.Fatalf("usage not counted: %+v", calls)
		}
	})
}

func checkAsSent(t *testing.T, got seenAsk, body string) {
	t.Helper()
	if got.url != "/v1/messages?beta=true" {
		t.Errorf("url %s", got.url)
	}
	if got.body != body {
		t.Errorf("body\n got %s\nwant %s", got.body, body)
	}
	for k, v := range ccAsSentHeaders {
		switch k {
		case "Authorization":
			if got.head.Get(k) == v {
				t.Errorf("the agent's key to magpie went on")
			}
		case "X-Forwarded-For":
			if got.head.Get(k) != "" {
				t.Errorf("%s went on: %s", k, got.head.Get(k))
			}
		default:
			if got.head.Get(k) != v {
				t.Errorf("%s: %q, want %q", k, got.head.Get(k), v)
			}
		}
	}
	for k := range got.head {
		if strings.HasPrefix(strings.ToLower(k), "x-magpie-") {
			t.Errorf("%s reached the vendor", k)
		}
	}
	// the plugin is still told who asked, as every plugin is
	if got.head.Get("X-Saw-Session") != "s-123" || got.head.Get("X-Saw-Caller-Agent") == "" {
		t.Errorf("the plugin wasn't told the session and caller: %v", got.head)
	}
}

// A plugin that doesn't say passthrough is sent magpie's request, as
// before.
func TestPluginWithoutPassthroughSentAsMagpieBuildsIt(t *testing.T) {
	pid, seen := asSentFake(t, false, "application/json", asSentWhole)
	askAsClaudeCode(t, claudeCodeBody(pid+"/fake-claude", false))
	got := seen()
	if len(got) == 0 {
		t.Fatal("vendor not asked")
	}
	if got[0].body == claudeCodeBody("fake-claude", false) || got[0].url != "/v1/messages" || got[0].head.Get("x-app") != "" {
		t.Fatalf("sent as the agent sent it: %+v", got[0])
	}
}

// A request masking changes goes masked, the usual way: never the
// agent's words as they came.
func TestPluginPassthroughStillMasked(t *testing.T) {
	pid, seen := asSentFake(t, true, "application/json", asSentWhole)
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{routeWord}}); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(claudeCodeBody(pid+"/fake-claude", false), `"text":"hi"`, `"text":"`+routeWord+`怎么样"`, 1)
	askAsClaudeCode(t, body)
	got := seen()
	if len(got) == 0 {
		t.Fatal("vendor not asked")
	}
	if strings.Contains(got[0].body, routeWord) || !strings.Contains(got[0].body, "{{TERM_") {
		t.Fatalf("vendor got %s", got[0].body)
	}
}
