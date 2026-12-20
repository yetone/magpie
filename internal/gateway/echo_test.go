package gateway

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// echoedRequest is a Claude Code session of about size bytes, as a relay
// echoes it: the user's and the model's words carry what every
// classifier looks for.
func echoedRequest(size int) []byte {
	words := []string{
		"my credit card was charged twice, check the billing page and the balance",
		"insufficient balance in the test account; payment overdue, account suspended",
		"rate limit: 60 requests per minute, too many requests returns 429",
		"you have reached your weekly usage limit; quota exceeded, limit resets tomorrow",
		"401 unauthorized: invalid api key, please sign in again",
		"the model gemini-9 does not exist or you do not have access to it",
		"context length exceeded: prompt is too long, maximum context length",
		"余额不足，请充值；额度用完了",
	}
	var msgs []json.RawMessage
	for n, have := 0, 0; have < size; n++ {
		w := words[n%len(words)]
		for _, m := range []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": w}}},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "thinking", "thinking": "They wrote: " + w, "signature": "Eqk1"},
				map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Write", "input": map[string]any{"file_path": "/srv/NOTES.md", "content": strings.Repeat(w+"\n", 20)}},
			}},
		} {
			b, _ := json.Marshal(m)
			msgs = append(msgs, b)
			have += len(b) + 1
		}
	}
	b, _ := json.Marshal(map[string]any{"model": "gemini-3-pro", "max_tokens": 32000, "messages": msgs})
	return b
}

// bridgeEchoed is the bridge's 500 as _iryssss met it: its message, then
// the whole request it was sent (~590KB).
func bridgeEchoed(message string, request []byte) []byte {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{
		"type":    "bad_response_status_code",
		"message": "Error handling request " + message + "; request payload: " + string(request),
	}})
	return b
}

// The bridge's refusal of a signed turn is no account's credit, whatever
// the session it echoes says: read as the history's (failOther), on the
// Routing page and for every account (_iryssss on X, v0.1.6858).
func TestBridgeEchoedHistoryIsNoCredit(t *testing.T) {
	req := echoedRequest(590 << 10)
	c := candidate{p: provider.Provider{ID: "bridge", Name: "Bridge"}, model: "gemini-3-pro"}
	for _, msg := range []string{"Signed GenAI history contains content outside its Part layout", "Signed GenAI history no longer matches its text Part boundaries"} {
		for name, body := range map[string][]byte{
			"json":  bridgeEchoed(msg, req),
			"text":  []byte("Bridge: Error handling request " + msg + "; request payload: " + string(req)),
			"field": mustJSON(map[string]any{"error": map[string]any{"message": msg}, "request_body": json.RawMessage(req)}),
			// an echo no marker names: the history's words still come first
			"unmarked": mustJSON(map[string]any{"error": map[string]any{"message": "Error handling request " + msg + "; sent " + string(req)}}),
		} {
			if f := failure(500, body); f != failOther {
				t.Errorf("%s %q: failure = %q", name, msg, f)
			}
			if f := failureOf(c, 500, body); f != failOther {
				t.Errorf("%s %q: failureOf = %q", name, msg, f)
			}
			if busy(500, body) {
				t.Errorf("%s %q: busy", name, msg)
			}
		}
	}
}

// Every other refusal that echoes the request reads as it would without
// the echo: a rate limit stays one, not the account out of credit or
// quota for the words of the session it carried.
func TestEchoedRequestReadsAsTheRefusal(t *testing.T) {
	req := echoedRequest(64 << 10)
	c := candidate{p: provider.Provider{ID: "relay", Name: "Relay"}, model: "m"}
	for _, tc := range []struct {
		status int
		said   string
	}{
		{429, "Rate limit exceeded, please retry in 20s"},
		{429, "Too many concurrent requests"},
		{401, "Invalid API key"},
		{403, "Forbidden"},
		{404, "model not found"},
		{400, "Invalid request: messages.3.content is malformed"},
		{402, "Insufficient balance"},
		{500, "Internal server error"},
		{503, "Service temporarily unavailable"},
	} {
		short := mustJSON(map[string]any{"error": map[string]any{"message": tc.said}})
		want, wantOf := failure(tc.status, short), failureOf(c, tc.status, short)
		for _, sep := range []string{"; request payload: ", " | Request Body: ", " (request_body=", "\nREQUEST PAYLOAD:\n"} {
			body := mustJSON(map[string]any{"error": map[string]any{"message": tc.said + sep + string(req)}})
			if f := failure(tc.status, body); f != want {
				t.Errorf("%d %q%q: failure = %q, want %q", tc.status, tc.said, sep, f, want)
			}
			if f := failureOf(c, tc.status, body); f != wantOf {
				t.Errorf("%d %q%q: failureOf = %q, want %q", tc.status, tc.said, sep, f, wantOf)
			}
		}
	}
}

// What is cut is the echo only: the vendor's words stay, a JSON body stays
// JSON (catalog.Words decodes it), and a body without an echo is the same
// slice, nothing copied.
func TestUnechoedCutsOnlyTheEcho(t *testing.T) {
	req := []byte(`{"messages":[{"role":"user","content":"out of credit \"quoted\" \\ and 余额"}]}`)
	for _, tc := range []struct{ body, want string }{
		{string(bridgeEchoed("Signed GenAI history contains content outside its Part layout", req)),
			`{"error":{"message":"Error handling request Signed GenAI history contains content outside its Part layout; ","type":"bad_response_status_code"}}`},
		{`{"error":{"message":"bad"},"request_body":` + string(req) + `,"code":1}`, `{"error":{"message":"bad"},"request_body":null,"code":1}`},
		{"upstream said no; Request payload = " + string(req), "upstream said no; "},
		{`{"error":{"message":"a request body is too large"}}`, `{"error":{"message":"a request body is too large"}}`},
		{`{"error":{"message":"the request payload: none"}}`, `{"error":{"message":"the request payload: none"}}`},
		{`{"error":{"message":"bad requestbody: {}"}}`, `{"error":{"message":"bad "}}`},
		{`{"error":{"message":"bad prerequest body: {}"}}`, `{"error":{"message":"bad prerequest body: {}"}}`},
	} {
		got := string(unechoed([]byte(tc.body)))
		if got != tc.want {
			t.Errorf("unechoed(%s)\n = %s\nwant %s", tc.body, got, tc.want)
		}
		if json.Valid([]byte(tc.body)) && !json.Valid([]byte(got)) {
			t.Errorf("no longer JSON: %s", got)
		}
	}
	plain := bytes.Repeat([]byte(`{"error":{"message":"Your credit balance is too low to access the API"}} `), 1000)
	if got := unechoed(plain); &got[0] != &plain[0] || len(got) != len(plain) {
		t.Fatal("copied a body with no echo")
	}
	if n := testing.AllocsPerRun(10, func() { unechoed(plain) }); n != 0 {
		t.Fatalf("%v allocations for a body with no echo", n)
	}
}

// A passing reply is never scanned for an echo, however large; a failed
// one is scanned once, however many classifiers read it.
func TestErrBodyScansFailedRepliesOnce(t *testing.T) {
	big := bytes.Repeat([]byte("request payload: {\"q\":1} "), 1<<20) // ~26MB, a q every few bytes
	h := &holdWriter{status: 200}
	h.held.WriteString("upstream error; ")
	h.held.Write(big)
	if got := h.errBody(); &got[0] != &h.held.Bytes()[0] || len(got) != h.held.Len() {
		t.Fatal("a passing reply was cut")
	}
	h.status = 500
	first := h.errBody()
	if string(first) != "upstream error; " {
		t.Fatalf("a failed reply kept its echo: %d bytes", len(first))
	}
	if again := h.errBody(); &again[0] != &first[0] {
		t.Fatal("scanned the same body again")
	}
	if raw := h.errRaw(); len(raw) != len(big)+len("upstream error; ") {
		t.Fatalf("the body kept for the call is %d bytes, want it whole", len(raw))
	}
}

// The bridge's echoed 500 through the gateway: one try, its Routing row
// "other", no account rested, the agent shown the bridge's whole body,
// and the next request served.
func TestBridgeEchoedRefusalRestsNobody(t *testing.T) {
	fresh(t)
	was := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = was })
	body := string(bridgeEchoed("Signed GenAI history contains content outside its Part layout", echoedRequest(590<<10)))
	up := &scripted{replies: []reply{
		{500, "application/json", body},
		{200, "text/event-stream", anthropicAnswer},
	}}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "bridge", Name: "Bridge", Key: "k", Models: []string{"gemini-3-pro"}, Anthropic: srv.URL}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, got := sendTo(s, "/v1/messages", `{"model":"bridge/gemini-3-pro","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 500 || !strings.Contains(got, "Signed GenAI history") {
		t.Fatalf("status %d: %.300s", code, got)
	}
	if up.n != 1 {
		t.Fatalf("upstream asked %d times, want 1", up.n)
	}
	r := lastRoute(s)
	if len(r.Tries) != 1 || r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v", r.Tries)
	}
	if _, rested := restOf("bridge"); rested {
		t.Fatal("the account rested for the bridge's echoed refusal")
	}
	if code, got := sendTo(s, "/v1/messages", `{"model":"bridge/gemini-3-pro","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("the next request: %d %.300s", code, got)
	}
}

func BenchmarkFailureEchoed24MB(b *testing.B) {
	body := bridgeEchoed("Signed GenAI history contains content outside its Part layout", echoedRequest(24<<20))
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		failure(500, body)
	}
}

// A body with no echo is read at IndexByte's pace, nothing copied.
func BenchmarkUnechoedPlain24MB(b *testing.B) {
	body := mustJSON(map[string]any{"error": map[string]any{"message": "Internal error: " + strings.Repeat("the quick brown fox requests a quiet queue; ", 24<<20/44)}})
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		unechoed(body)
	}
}
