package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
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
			if f := failureOf(&c, 500, body); f != failOther {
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
		want, wantOf := failure(tc.status, short), failureOf(&c, tc.status, short)
		for _, sep := range []string{"; request payload: ", " | Request Body: ", " (request_body=", "\nREQUEST PAYLOAD:\n"} {
			body := mustJSON(map[string]any{"error": map[string]any{"message": tc.said + sep + string(req)}})
			if f := failure(tc.status, body); f != want {
				t.Errorf("%d %q%q: failure = %q, want %q", tc.status, tc.said, sep, f, want)
			}
			if f := failureOf(&c, tc.status, body); f != wantOf {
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
		got := string(provider.Unechoed([]byte(tc.body)))
		if got != tc.want {
			t.Errorf("provider.Unechoed(%s)\n = %s\nwant %s", tc.body, got, tc.want)
		}
		if json.Valid([]byte(tc.body)) && !json.Valid([]byte(got)) {
			t.Errorf("no longer JSON: %s", got)
		}
	}
	plain := bytes.Repeat([]byte(`{"error":{"message":"Your credit balance is too low to access the API"}} `), 1000)
	if got := provider.Unechoed(plain); &got[0] != &plain[0] || len(got) != len(plain) {
		t.Fatal("copied a body with no echo")
	}
	if n := testenv.AllocsPerRun(10, func() { provider.Unechoed(plain) }); n != 0 {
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

// The session a relay echoes in its error is the user's and the model's
// words, not the vendor's: a reset time, a refused prompt or a safety
// filter written there rests nobody for that long, fails nothing as the
// prompt's or the filter's, and puts nothing beside the error the agent
// gets (#10873).
func TestEchoedSessionIsNotTheVendors(t *testing.T) {
	back := strconv.FormatInt(time.Now().Add(5*time.Hour).Unix(), 10)
	req := mustJSON(map[string]any{"model": "gemini-3-pro", "messages": []any{
		map[string]any{"role": "user", "content": "Claude said: usage limit reached|" + back},
		map[string]any{"role": "assistant", "content": "the system prompt carries another agent's identity line, so it refused"},
		map[string]any{"role": "user", "content": "and then: Safeguards flagged this message. See anthropic.com/legal/aup"},
	}})
	for name, body := range map[string][]byte{
		"json":  bridgeEchoed("Signed GenAI history contains content outside its Part layout", req),
		"text":  []byte("Bridge: Error handling request Signed GenAI history contains content outside its Part layout; request payload: " + string(req)),
		"field": mustJSON(map[string]any{"error": map[string]any{"message": "Signed GenAI history contains content outside its Part layout"}, "request_body": json.RawMessage(req)}),
	} {
		if d := resetsAt(body, time.Now()); d != 0 {
			t.Errorf("%s: resets in %v", name, d)
		}
		if promptRefused(500, body) {
			t.Errorf("%s: read as the prompt refused", name)
		}
		if note, ok := policyRefusal(body); ok {
			t.Errorf("%s: read as the safety filter: %q", name, note)
		}
		h := http.Header{}
		keepRetry(h, http.Header{}, body)
		if len(h) != 0 {
			t.Errorf("%s: noted %v", name, h)
		}
		if !userMayRetry(500, body) {
			t.Errorf("%s: not the user's to retry", name)
		}
	}
	// the vendor's own words still say so
	own := mustJSON(map[string]any{"error": map[string]any{"message": "usage limit reached|" + back}, "request_body": json.RawMessage(req)})
	if resetsAt(own, time.Now()) == 0 {
		t.Error("the vendor's own reset time not read")
	}
}

// A bridge's 500 whose echoed session holds the words of its system-text
// refusal ("GenAI systemInstruction can only represent text system
// blocks", the user quoting it) is no such refusal: the turn isn't asked
// again without its system blocks, and nothing is learned (#10873).
func TestBridgeEchoedSystemWordsLearnNothing(t *testing.T) {
	fresh(t)
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(500)
		session := mustJSON(map[string]any{"messages": []any{map[string]any{"role": "user", "content": "it said GenAI systemInstruction can only represent text system blocks, why?"}}})
		w.Write(bridgeEchoed("Signed GenAI history contains content outside its Part layout", session))
	}))
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: "bridge", Name: "Bridge", Key: "k", Anthropic: srv.URL, Models: []string{"claude-opus-5-5", "claude-sonnet-5-5"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(advisorTurn("bridge/claude-sonnet-5-5", "bridge/claude-opus-5-5"))))
	if rec.Code < 500 || !strings.Contains(rec.Body.String(), "Signed GenAI history") {
		t.Errorf("status %d: %.300s", rec.Code, rec.Body)
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the bridge was asked %d times, want 1", n)
	}
	if !s.fits(p.ID, shapeDeferred, provider.Anthropic) || !s.fits(p.ID, shapeTurnSystem, provider.Anthropic) {
		t.Error("a shape learned from the echoed session")
	}
}

func BenchmarkWriteVendorErrorFrom(b *testing.B) {
	p := provider.Provider{ID: "bridge", Name: "Bridge"}
	res := &http.Response{StatusCode: 500, Status: "500 Internal Server Error", Header: http.Header{"Content-Type": {"application/json"}}}
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"Small", []byte(`{"error":{"message":"server busy","type":"bad_response_status_code"}}`)},
		{"Echo590K", bridgeEchoed("Signed GenAI history contains content outside its Part layout", echoedRequest(590<<10))},
	} {
		msg := explained(p, "gemini-3-pro", res, tc.body)
		for _, m := range []struct {
			name string
			text string
		}{{"Explained", msg}, {"Default", ""}} {
			b.Run(tc.name+"/"+m.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					writeVendorErrorFrom(httptest.NewRecorder(), provider.Anthropic, provider.Anthropic, p, res, m.text, tc.body)
				}
			})
		}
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
		provider.Unechoed(body)
	}
}

// #10841: a plain (not echoed) oversized failed reply is classified in
// milliseconds rather than scanning the entire 24MB body in regexes,
// while still detecting error words near the start or end (including
// \uXXXX escapes) and respecting originGuess / URL stripping.
func TestFailureOversizedPlainBody(t *testing.T) {
	filler := strings.Repeat("the quick brown fox requests a quiet queue; ", (2<<20)/44)
	cases := []struct {
		name   string
		status int
		body   []byte
		want   string
	}{
		{"plain 500", 500, mustJSON(map[string]any{"error": map[string]any{"message": "Internal error: " + filler}}), failOther},
		{"head credit", 400, []byte(`{"error":{"message":"insufficient balance: ` + filler + `"}}`), failCredit},
		{"tail rate", 429, []byte(`{"pad":"` + filler + `","error":{"message":"Rate limit exceeded, retry in 20s"}}`), failRate},
		{"head unicode credit", 400, []byte(`{"error":{"message":"\u4f59\u989d\u4e0d\u8db3: ` + filler + `"}}`), failCredit},
		{"tail high demand", 503, []byte(`{"pad":"` + filler + `","error":{"message":"We are experiencing high demand right now"}}`), failOther},
	}
	for _, tc := range cases {
		if got := failure(tc.status, tc.body); got != tc.want {
			t.Errorf("%s: failure = %q, want %q", tc.name, got, tc.want)
		}
	}
	// demanded() on an oversized body: still matches tail demand, still ignores CDN originGuess
	if !demanded([]byte(filler + " We are experiencing high demand right now")) {
		t.Error("demanded missed high demand in tail of oversized body")
	}
	if demanded([]byte("The origin web server is overloaded. " + filler)) {
		t.Error("demanded misread CDN originGuess in head of oversized body")
	}
	// plain 24MB failure() stays fast (was ~13s before #10841)
	big24 := mustJSON(map[string]any{"error": map[string]any{"message": "Internal error: " + strings.Repeat("the quick brown fox requests a quiet queue; ", (24<<20)/44)}})
	start := time.Now()
	if got := failure(500, big24); got != failOther {
		t.Fatalf("24MB plain 500 = %q, want %q", got, failOther)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("failure(500, 24MB plain) took %v, want < 2s", took)
	}
}

func BenchmarkFailurePlain24MB(b *testing.B) {
	body := mustJSON(map[string]any{"error": map[string]any{"message": "Internal error: " + strings.Repeat("the quick brown fox requests a quiet queue; ", (24<<20)/44)}})
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		failure(500, body)
	}
}

func BenchmarkDemandedPlain24MB(b *testing.B) {
	body := mustJSON(map[string]any{"error": map[string]any{"message": "Internal error: " + strings.Repeat("the quick brown fox requests a quiet queue; ", (24<<20)/44)}})
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		demanded(body)
	}
}
