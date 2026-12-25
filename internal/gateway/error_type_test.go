package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// typedErrors are how OpenRouter says one failure in each protocol: its
// canonical error_type where that protocol has it, beside the protocol's
// own coarser type (openrouter.ai/docs/api/reference/errors-and-debugging).
func typedErrors(name string, status int) map[provider.Protocol]string {
	messages := map[int]string{401: "authentication_error", 402: "billing_error", 429: "rate_limit_error",
		500: "api_error", 502: "api_error", 503: "overloaded_error", 504: "overloaded_error"}[status]
	if messages == "" {
		messages = "invalid_request_error"
	}
	code := map[string]string{"rate_limit_exceeded": "rate_limit_exceeded", "context_length_exceeded": "invalid_prompt",
		"invalid_request": "invalid_prompt", "refusal": "invalid_prompt"}[name]
	if code == "" {
		code = "server_error"
	}
	return map[provider.Protocol]string{
		provider.Anthropic: fmt.Sprintf(`{"type":"error","error":{"type":%q,"error_type":%q,"message":"Provider returned error"}}`, messages, name),
		provider.Chat: fmt.Sprintf(`{"id":"gen-1","object":"chat.completion.chunk","error":{"code":%d,"message":"Provider returned error",`+
			`"metadata":{"provider_name":"Up","error_type":%q}},"choices":[{"index":0,"delta":{"content":""},"finish_reason":"error"}]}`, status, name),
		provider.Responses: fmt.Sprintf(`{"type":"response.failed","response":{"id":"r1","object":"response","status":"failed","error_type":%q,`+
			`"error":{"code":%q,"message":"Provider returned error"}}}`, name, code),
	}
}

// The status a stream's error fails as is the one its canonical type
// stands for: on Messages and Responses a rate limit, a sign-in refused
// and a parameter too large came with the same words, and max_tokens
// "exceeded" read as a rate limit, which rested the account (cxzlw on
// Discord).
func TestTypedErrorIsItsStatus(t *testing.T) {
	for name, want := range map[string]int{
		"max_tokens_exceeded":  400,
		"token_limit_exceeded": 400,
		"authentication":       401,
		"payment_required":     402,
		"permission_denied":    403,
		"not_found":            404,
		"rate_limit_exceeded":  429,
		"server":               500,
		"provider_unavailable": 502,
		"provider_overloaded":  503,
		"timeout":              504,
	} {
		for proto, ev := range typedErrors(name, want) {
			if got := eventStatus(ev); got != want {
				t.Errorf("%s on %s fails as %d, want %d", name, proto, got, want)
			}
			if got := provider.ErrorType([]byte(ev)); got != name {
				t.Errorf("%s on %s is noted as %q", name, proto, got)
			}
		}
		// a whole reply under a 200
		body := fmt.Sprintf(`{"type":"error","error":{"type":"api_error","error_type":%q,"message":"Provider returned error"}}`, name)
		if got := carriedStatus(200, []byte(body)); got != want {
			t.Errorf("%s in a 200 fails as %d, want %d", name, got, want)
		}
	}
}

// A content policy's refusal is the request's, whichever protocol says it:
// another member is asked and the account isn't rested.
func TestTypedPolicyRefusal(t *testing.T) {
	for _, name := range []string{"content_policy_violation", "refusal"} {
		for proto, ev := range typedErrors(name, 403) {
			kind, status, msg := eventOf("", []byte(ev))
			if kind != eventRefusalError || status != refusedStatus || !strings.Contains(msg, "Provider returned error") {
				t.Errorf("%s on %s: kind %d status %d %q, want the filter's refusal in the vendor's words", name, proto, kind, status, msg)
			}
			if code, _, _ := filterRefused(ev); code != name {
				t.Errorf("%s on %s: a translation keeps %q", name, proto, code)
			}
		}
	}
}

// An error_type that isn't OpenRouter's is a vendor's own word.
func TestOtherErrorTypeIsNoStatus(t *testing.T) {
	body := `{"type":"error","error":{"type":"api_error","error_type":"QuotaThing","message":"Provider returned error"}}`
	if name, status := provider.TypedError([]byte(body)); name != "" || status != 0 {
		t.Fatalf("read %q %d", name, status)
	}
	if got := provider.ErrorType([]byte(body)); got != "api_error" {
		t.Fatalf("noted as %q", got)
	}
	// nor is one a request echoed in an error's words says
	echo := `{"error":{"message":"bad input: {\"error_type\":\"rate_limit_exceeded\"}","type":"invalid_request_error"}}`
	if name, _ := provider.TypedError([]byte(echo)); name != "" {
		t.Fatalf("read %q from quoted words", name)
	}
}

// The type reaches the agent and the usage row in every pair of protocols,
// a stream begun or an error before it: a conversation too long is said as
// one, for the agent to compact.
func TestTypedErrorReachesTheAgent(t *testing.T) {
	starts := map[provider.Protocol]string{
		provider.Anthropic: "event: message_start\n" + `data: {"type":"message_start","message":{"id":"gen-1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}` + "\n\n" +
			"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
			"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello there"}}` + "\n\n",
		provider.Chat: `data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hello there"}}]}` + "\n\n",
		provider.Responses: "event: response.created\n" + `data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}` + "\n\n" +
			"event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_1","delta":"hello there"}` + "\n\n",
	}
	events := map[provider.Protocol]string{provider.Anthropic: "event: error\n", provider.Responses: "event: response.failed\n"}
	for speaks, start := range starts {
		for _, ask := range []struct{ name, path, body string }{
			{"messages", "/v1/messages", `{"model":"one/m1","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
			{"chat", "/v1/chat/completions", `{"model":"one/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
			{"responses", "/v1/responses", `{"model":"one/m1","stream":true,"input":"hi"}`},
		} {
			for _, name := range []string{"context_length_exceeded", "max_tokens_exceeded"} {
				t.Run(fmt.Sprintf("%s to %s/%s", ask.name, speaks, name), func(t *testing.T) {
					fresh(t)
					up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						io.ReadAll(r.Body)
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, start+events[speaks]+"data: "+typedErrors(name, 400)[speaks]+"\n\n")
					}))
					t.Cleanup(up.Close)
					p := provider.Provider{ID: "one", Name: "One", Key: "k", Models: []string{"m1"}}
					switch speaks {
					case provider.Anthropic:
						p.Anthropic = up.URL
					case provider.Chat:
						p.Chat = up.URL + "/v1"
					case provider.Responses:
						p.Responses = up.URL + "/v1"
					}
					if err := provider.Save(p); err != nil {
						t.Fatal(err)
					}
					_, out := postTo(t, New(), ask.path, ask.body)
					if !strings.Contains(out, name) {
						t.Errorf("the agent wasn't told %s:\n%s", name, out)
					}
					if rows := usageRows(t, "", 1); len(rows) != 1 || rows[0].ErrType != name {
						t.Errorf("%d rows, noted as %q", len(rows), rows[0].ErrType)
					}
				})
			}
		}
	}
}

// An error answered after magpie's keep-alive has only the stream to be
// said in: its status is sent. The agent is told the canonical type there
// too, a conversation too long in the words its agent compacts on, and the
// usage row notes it.
func TestTypedErrorAfterKeepAlive(t *testing.T) {
	for _, name := range []string{"context_length_exceeded", "max_tokens_exceeded", "content_policy_violation"} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			keepFast(t, keepaliveGap, 20*time.Millisecond, keepaliveLongest)
			k := keepHeldAfter
			keepHeldAfter = 30 * time.Millisecond
			t.Cleanup(func() { keepHeldAfter = k })
			heard := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				select {
				case <-heard:
				case <-time.After(5 * time.Second):
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(map[bool]int{true: 403, false: 400}[name == "content_policy_violation"])
				io.WriteString(w, typedErrors(name, 400)[provider.Anthropic])
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "one", Name: "One", Key: "k", Models: []string{"claude-opus-5-5"}, Anthropic: up.URL}); err != nil {
				t.Fatal(err)
			}
			refusalGroup(t, "one/claude-opus-5-5")
			_, out := ask(t, New(), heard)
			if !strings.Contains(out, ": keepalive") || !strings.Contains(out, "event: error") {
				t.Fatalf("not an error after a keep-alive:\n%s", out)
			}
			want := name
			if name == "content_policy_violation" {
				want = "refused this request (safety filter: content_filter)" // magpie's words for it
			}
			if !strings.Contains(out, want) {
				t.Errorf("the agent wasn't told %s:\n%s", want, out)
			}
			if name == "context_length_exceeded" && !strings.Contains(out, "prompt is too long") {
				t.Errorf("an overflow isn't in Claude Code's words:\n%s", out)
			}
			if rows := usageRows(t, "", 1); rows[0].ErrType != name {
				t.Errorf("noted as %q", rows[0].ErrType)
			}
		})
	}
}
