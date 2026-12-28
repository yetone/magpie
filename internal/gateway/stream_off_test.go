package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// geminiWhole is a relay's generateContent reply, whole.
const geminiWhole = `{"candidates":[{"content":{"role":"model","parts":[{"text":"pong"}]},"finishReason":"STOP","index":0}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6},"modelVersion":"gemini-3-flash"}`

// chatWholeReply is a relay's chat.completion, whole.
const chatWholeReply = `{"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"pong"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`

// wholeOnlyRelay is the reporter's relay (Jacknam23118929 on X): under
// /hang it answers a whole request at once and leaves a streamed one
// hanging, sending nothing, until the test ends; under /ok it streams
// as any Gemini API does. It records what each request asked.
type wholeOnlyRelay struct {
	*httptest.Server
	mu    sync.Mutex
	asked []relayAsk
}

type relayAsk struct {
	path, query, accept string
	body                map[string]any
}

func newWholeOnlyRelay(t *testing.T) *wholeOnlyRelay {
	t.Helper()
	release := make(chan struct{})
	u := &wholeOnlyRelay{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		if r.Method == http.MethodPost {
			// a request for a reply, not a model list
			u.mu.Lock()
			u.asked = append(u.asked, relayAsk{r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept"), body})
			u.mu.Unlock()
		}
		hang := func() {
			// the stream begins with nothing, ever
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}
		switch {
		case strings.HasSuffix(r.URL.Path, ":streamGenerateContent"):
			if strings.HasPrefix(r.URL.Path, "/hang/") {
				hang()
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+geminiWhole+"\n\n")
		case strings.HasSuffix(r.URL.Path, ":generateContent"):
			// indented, as Google's API writes it
			var b bytes.Buffer
			json.Indent(&b, []byte(geminiWhole), "", "  ")
			w.Header().Set("Content-Type", "application/json; charset=UTF-8")
			w.Write(b.Bytes())
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			if body["stream"] == true {
				hang()
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, chatWholeReply)
		default:
			http.NotFound(w, r)
		}
	}))
	// the hanging handlers let go first, then the server closes
	t.Cleanup(u.Close)
	t.Cleanup(func() { close(release) })
	return u
}

func (u *wholeOnlyRelay) last() relayAsk {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.asked) == 0 {
		return relayAsk{}
	}
	return u.asked[len(u.asked)-1]
}

// ask sends one request through the gateway, given far more than the
// relay takes to answer whole; on the old code a streamed request hangs
// to this bound.
func askBounded(t *testing.T, s *Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)).WithContext(ctx))
	return rec
}

// Jacknam23118929 on X: a relay's Gemini API answers generateContent and
// leaves streamGenerateContent hanging. With StreamOff the relay is asked
// for every reply whole, a streamed client gets it as its stream, a whole
// one as it asked, and a provider without it is asked streamed as ever.
func TestStreamOffAsksGeminiWhole(t *testing.T) {
	fresh(t)
	up := newWholeOnlyRelay(t)
	for _, p := range []provider.Provider{
		{ID: "relay", Name: "Relay", Key: "k", Gemini: up.URL + "/hang/v1beta", Models: []string{"gemini-3-flash"}, StreamOff: true},
		{ID: "plain", Name: "Plain", Key: "k", Gemini: up.URL + "/ok/v1beta", Models: []string{"gemini-3-flash"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	gemini := `{"contents":[{"role":"user","parts":[{"text":"ping"}]}]}`
	chat := func(stream bool) string {
		return `{"model":"relay/gemini-3-flash","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `,"messages":[{"role":"user","content":"ping"}]}`
	}
	for _, c := range []struct {
		name, path, body string
		stream           bool
	}{
		{"a Gemini client's stream, relayed", "/v1beta/models/relay/gemini-3-flash:streamGenerateContent?alt=sse", gemini, true},
		{"a Gemini client's whole request", "/v1beta/models/relay/gemini-3-flash:generateContent", gemini, false},
		{"a Chat client's stream, translated", "/v1/chat/completions", chat(true), true},
		{"a Chat client's whole request, translated", "/v1/chat/completions", chat(false), false},
		{"an Anthropic client's stream, translated", "/v1/messages", `{"model":"relay/gemini-3-flash","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"ping"}]}`, true},
	} {
		rec := askBounded(t, s, c.path, c.body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
			t.Errorf("%s: %d %q, want the reply", c.name, rec.Code, rec.Body.String())
			continue
		}
		if sse := strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream"); sse != c.stream {
			t.Errorf("%s: Content-Type %q", c.name, rec.Header().Get("Content-Type"))
		}
		got := up.last()
		if got.path != "/hang/v1beta/models/gemini-3-flash:generateContent" || got.query != "" || got.accept != "application/json" {
			t.Errorf("%s: the relay was asked %+v, want generateContent whole", c.name, got)
		}
	}
	// a provider without it is asked for the stream, as before
	rec := askBounded(t, s, "/v1beta/models/plain/gemini-3-flash:streamGenerateContent?alt=sse", gemini)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("plain: %d %q", rec.Code, rec.Body.String())
	}
	if got := up.last(); got.path != "/ok/v1beta/models/gemini-3-flash:streamGenerateContent" || got.query != "alt=sse" {
		t.Errorf("plain was asked %+v, want streamGenerateContent?alt=sse", got)
	}
	rec = askBounded(t, s, "/v1/chat/completions", strings.Replace(chat(true), "relay/", "plain/", 1))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("plain chat: %d %q", rec.Code, rec.Body.String())
	}
	if got := up.last(); !strings.HasSuffix(got.path, ":streamGenerateContent") {
		t.Errorf("plain chat was asked %+v, want the stream", got)
	}
}

// The other APIs share it: a Chat relay is asked "stream": false, with no
// stream_options, and its chat.completion comes back as the stream a
// Chat client asked (relayed) and an Anthropic client asked (translated).
func TestStreamOffAsksChatWhole(t *testing.T) {
	fresh(t)
	up := newWholeOnlyRelay(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: up.URL + "/hang/v1", Models: []string{"m"}, StreamOff: true}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for _, c := range []struct{ name, path, body, end string }{
		{"a Chat client's stream", "/v1/chat/completions", `{"model":"relay/m","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"ping"}]}`, "data: [DONE]"},
		{"an Anthropic client's stream", "/v1/messages", `{"model":"relay/m","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"ping"}]}`, "message_stop"},
	} {
		rec := askBounded(t, s, c.path, c.body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") || !strings.Contains(rec.Body.String(), c.end) {
			t.Errorf("%s: %d %q, want the reply streamed", c.name, rec.Code, rec.Body.String())
			continue
		}
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
			t.Errorf("%s: Content-Type %q", c.name, rec.Header().Get("Content-Type"))
		}
		got := up.last()
		if got.body["stream"] != false || got.body["stream_options"] != nil || got.accept != "application/json" {
			t.Errorf("%s: the relay was asked %+v, want stream false and no stream_options", c.name, got)
		}
	}
}

// endless is a reply whose vendor never stops sending; read is how much of
// it was taken.
type endless struct {
	read   int64
	closed bool
}

func (e *endless) Read(b []byte) (int, error) {
	if e.read > 64<<20 {
		return 0, io.EOF // the test ends without the limit too
	}
	for i := range b {
		b[i] = 'x'
	}
	e.read += int64(len(b))
	return len(b), nil
}

func (e *endless) Close() error { e.closed = true; return nil }

// A whole reply is held to be made a stream, so one without an end is given
// up on; one as long as may be is still read.
func TestStreamedWholeEnds(t *testing.T) {
	was := wholeMost
	wholeMost = 1 << 20
	t.Cleanup(func() { wholeMost = was })
	e := &endless{}
	res := streamedWhole(provider.Chat, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: e})
	b, err := io.ReadAll(res.Body)
	if err == nil || len(b) != 0 || !e.closed || e.read > 4<<20 {
		t.Errorf("read %d bytes of it, gave %d on, closed %v: %v", e.read, len(b), e.closed, err)
	}
	fits := strings.Repeat("x", 1<<20)
	res = streamedWhole(provider.Chat, &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(fits))})
	if b, err := io.ReadAll(res.Body); err != nil || string(b) != fits {
		t.Errorf("one just as long: %d bytes, %v", len(b), err)
	}
}

// A refusal, a reply that streams anyway and a body that is no reply go
// on as they came; a request not asked streamed is left as it was.
func TestStreamedWholeLeavesTheRest(t *testing.T) {
	mk := func(code int, ct, body string) *http.Response {
		h := http.Header{}
		h.Set("Content-Type", ct)
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
	}
	for _, c := range []struct {
		name string
		to   provider.Protocol
		res  *http.Response
		want string
	}{
		{"a refusal", provider.Gemini, mk(429, "application/json", `{"error":{"code":429}}`), `{"error":{"code":429}}`},
		{"a stream anyway", provider.Chat, mk(200, "text/event-stream", "data: {}\n\n"), "data: {}\n\n"},
		{"a stream without its type", provider.Gemini, mk(200, "application/json", "data: {}\n\n"), "data: {}\n\n"},
		{"no reply", provider.Chat, mk(200, "application/json", "<html>"), "<html>"},
	} {
		res := streamedWhole(c.to, c.res)
		b, _ := io.ReadAll(res.Body)
		if string(b) != c.want || res.Header.Get("Content-Type") != c.res.Header.Get("Content-Type") {
			t.Errorf("%s: %q %q", c.name, b, res.Header.Get("Content-Type"))
		}
	}
	// as Google's API writes it, indented: one line on the stream
	var indented bytes.Buffer
	json.Indent(&indented, []byte(geminiWhole), "", "  ")
	res := streamedWhole(provider.Gemini, mk(200, "application/json", indented.String()))
	b, _ := io.ReadAll(res.Body)
	if string(b) != "data: "+geminiWhole+"\n\n" || res.Header.Get("Content-Type") != "text/event-stream" || res.ContentLength != -1 {
		t.Errorf("a whole Gemini reply: %q %q", b, res.Header.Get("Content-Type"))
	}
	for _, to := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		in := `{"model":"m","messages":[]}`
		if path, out, whole := askedWhole(to, "/x", []byte(in)); whole || path != "/x" || string(out) != in {
			t.Errorf("%s: a request not streamed was changed: %v %s", to, whole, out)
		}
		in = `{"model":"m", "stream": true ,"x":1}`
		if _, out, whole := askedWhole(to, "/x", []byte(in)); !whole || string(out) != `{"model":"m", "stream": false ,"x":1}` {
			t.Errorf("%s: %v %s", to, whole, out)
		}
	}
	if path, _, whole := askedWhole(provider.Gemini, "/models/m:countTokens", nil); whole || path != "/models/m:countTokens" {
		t.Errorf("countTokens: %v %s", whole, path)
	}
}
