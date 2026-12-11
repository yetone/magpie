package gateway

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// gmiAsk is one request a fake Gemini API was sent.
type gmiAsk struct {
	path, key, auth string
	body            []byte
}

// gmiRelay is a Gemini-native relay as GMI Cloud's answered #9764: a
// request with no Authorization: Bearer is "401 missing_token", one whose
// body names no model "400 Missing model". bearerOff makes it take
// x-goog-api-key and refuse a Bearer token instead; refuseAll refuses both.
type gmiRelay struct {
	mu                   sync.Mutex
	asks                 []gmiAsk
	bearerOff, refuseAll bool
}

func (g *gmiRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	g.asks = append(g.asks, gmiAsk{r.URL.RequestURI(), r.Header.Get("x-goog-api-key"), r.Header.Get("Authorization"), b})
	bearerOff, refuseAll := g.bearerOff, g.refuseAll
	g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	signed := r.Header.Get("Authorization") == "Bearer gmi-key"
	if bearerOff {
		signed = r.Header.Get("x-goog-api-key") == "gmi-key" && r.Header.Get("Authorization") == ""
	}
	if refuseAll || !signed {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"missing_token"}`)
		return
	}
	if !gjson.GetBytes(b, "model").Exists() {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":"Missing model"}`)
		return
	}
	if strings.Contains(r.URL.Path, ":streamGenerateContent") {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hello-"}]}}],"modelVersion":"gemini-4-neon"}`,
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"from-gmi"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3,"totalTokenCount":10}}`,
		))
		return
	}
	io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello-from-gmi"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3,"totalTokenCount":10}}`)
}

func (g *gmiRelay) take() []gmiAsk {
	g.mu.Lock()
	defer g.mu.Unlock()
	a := g.asks
	g.asks = nil
	return a
}

// #9764 (aiandcloud on X, tao12345666333): a custom provider's Gemini URL
// at GMI Cloud's relay, google/gemini-4-neon asked on the Gemini API from
// Codex. Every route reaches the relay with the model in the body as
// well as the path, and the key, refused in x-goog-api-key, goes as a
// Bearer token: asked again once, then so from the first answer on.
func TestGeminiRelayGetsModelAndBearer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	provider.ForgetGeminiBearers()
	t.Cleanup(provider.ForgetGeminiBearers)
	relay := &gmiRelay{}
	up := httptest.NewServer(relay)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "gm", Name: "GMI", Key: "gmi-key", Gemini: up.URL + "/v1beta", Models: []string{"google/gemini-4-neon"}}); err != nil {
		t.Fatal(err)
	}
	const at = "/v1beta/models/google/gemini-4-neon:"
	gem := `{"contents":[{"role":"user","parts":[{"text":"hi there"}]}]}`
	for i, c := range []struct{ name, path, body, want string }{
		{"responses stream", "/v1/responses", `{"model":"gm/google/gemini-4-neon","stream":true,"input":"hi there"}`, "from-gmi"},
		{"chat", "/v1/chat/completions", `{"model":"gm/google/gemini-4-neon","messages":[{"role":"user","content":"hi there"}]}`, "hello-from-gmi"},
		{"messages", "/v1/messages", `{"model":"gm/google/gemini-4-neon","max_tokens":64,"messages":[{"role":"user","content":"hi there"}]}`, "hello-from-gmi"},
		{"gemini stream", "/v1beta/models/gm/google/gemini-4-neon:streamGenerateContent?alt=sse", gem, "from-gmi"},
		{"gemini json", "/v1beta/models/gm/google/gemini-4-neon:generateContent", gem, "hello-from-gmi"},
	} {
		code, body := post(t, c.path, c.body)
		if code != 200 || !strings.Contains(body, c.want) {
			t.Fatalf("%s: %d %s", c.name, code, body)
		}
		asks := relay.take()
		if i == 0 {
			// the first: x-goog-api-key refused, asked again as a Bearer
			if len(asks) != 2 || asks[0].key != "gmi-key" || asks[0].auth != "" || asks[1].key != "" || asks[1].auth != "Bearer gmi-key" || asks[0].path != asks[1].path {
				t.Fatalf("%s: asked %+v", c.name, asks)
			}
			asks = asks[1:]
		}
		if len(asks) != 1 {
			t.Fatalf("%s: asked %d times: %+v", c.name, len(asks), asks)
		}
		a := asks[0]
		if !strings.HasPrefix(a.path, at) {
			t.Errorf("%s: asked %s", c.name, a.path)
		}
		if a.key != "" || a.auth != "Bearer gmi-key" {
			t.Errorf("%s: signed key=%q auth=%q", c.name, a.key, a.auth)
		}
		if m := gjson.GetBytes(a.body, "model").String(); m != "google/gemini-4-neon" {
			t.Errorf("%s: body model %q: %s", c.name, m, a.body)
		}
		if !strings.Contains(gjson.GetBytes(a.body, "contents").Raw, "hi there") {
			t.Errorf("%s: contents %s", c.name, a.body)
		}
	}
}

// A relay that takes x-goog-api-key is asked with it alone, once; one
// that refuses the key both ways answers the client with its first
// refusal, and nothing is learned from it.
func TestGeminiRelayBearerOnlyWhenRefused(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	provider.ForgetGeminiBearers()
	t.Cleanup(provider.ForgetGeminiBearers)
	relay := &gmiRelay{bearerOff: true}
	up := httptest.NewServer(relay)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "gm", Name: "GMI", Key: "gmi-key", Gemini: up.URL + "/v1beta", Models: []string{"google/gemini-4-neon"}}); err != nil {
		t.Fatal(err)
	}
	chat := `{"model":"gm/google/gemini-4-neon","messages":[{"role":"user","content":"hi there"}]}`
	for range 2 {
		code, body := post(t, "/v1/chat/completions", chat)
		if code != 200 || !strings.Contains(body, "hello-from-gmi") {
			t.Fatalf("x-goog-api-key relay: %d %s", code, body)
		}
		if asks := relay.take(); len(asks) != 1 || asks[0].key != "gmi-key" || asks[0].auth != "" {
			t.Fatalf("x-goog-api-key relay asked %+v", asks)
		}
	}

	relay.mu.Lock()
	relay.bearerOff, relay.refuseAll = false, true
	relay.mu.Unlock()
	for range 2 {
		code, body := post(t, "/v1/chat/completions", chat)
		if code == 200 || !strings.Contains(body, "missing_token") {
			t.Fatalf("refused both ways: %d %s", code, body)
		}
		asks := relay.take()
		if len(asks) == 0 || asks[0].key != "gmi-key" || asks[0].auth != "" {
			t.Fatalf("refused both ways: asked %+v", asks)
		}
		for _, a := range asks {
			if a.auth != "" && a.auth != "Bearer gmi-key" {
				t.Fatalf("refused both ways: signed %+v", a)
			}
		}
	}
}

// The user's own Authorization header is theirs: a relay refusing the key
// in x-goog-api-key beside it is not asked again with magpie's Bearer.
func TestGeminiRelayKeepsUsersAuthorization(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	provider.ForgetGeminiBearers()
	t.Cleanup(provider.ForgetGeminiBearers)
	relay := &gmiRelay{}
	up := httptest.NewServer(relay)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "gm", Name: "GMI", Key: "gmi-key", Gemini: up.URL + "/v1beta", Models: []string{"google/gemini-4-neon"}, Headers: map[string]string{"Authorization": "Bearer users-own"}}); err != nil {
		t.Fatal(err)
	}
	code, _ := post(t, "/v1/chat/completions", `{"model":"gm/google/gemini-4-neon","messages":[{"role":"user","content":"hi there"}]}`)
	if code == 200 {
		t.Fatalf("answered with the user's own token refused")
	}
	for _, a := range relay.take() {
		if a.auth != "Bearer users-own" {
			t.Fatalf("signed %+v", a)
		}
	}
}

// Google's own Gemini API is asked as before #9764: the model in the path
// alone, the key in x-goog-api-key alone, and a 401 never asked again
// with the key as a Bearer token.
func TestGoogleGeminiUnchangedByRelayRules(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	provider.ForgetGeminiBearers()
	t.Cleanup(provider.ForgetGeminiBearers)
	var (
		mu     sync.Mutex
		asks   []gmiAsk
		refuse bool
	)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		asks = append(asks, gmiAsk{r.Host + r.URL.RequestURI(), r.Header.Get("x-goog-api-key"), r.Header.Get("Authorization"), b})
		no := refuse
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if no {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":401,"message":"API key not valid","status":"UNAUTHENTICATED"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"from-google"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}`))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "gnative", Name: "Gemini API", Key: "AIza-k", Gemini: "http://generativelanguage.googleapis.com/v1beta", Models: []string{"gemini-2.5-pro"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	addr := strings.TrimPrefix(up.URL, "http://")
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	ask := func() (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"gnative/gemini-2.5-pro","messages":[{"role":"user","content":"hi there"}]}`)))
		return rec.Code, rec.Body.String()
	}
	take := func() []gmiAsk {
		mu.Lock()
		defer mu.Unlock()
		a := asks
		asks = nil
		return a
	}
	code, body := ask()
	if code != 200 || !strings.Contains(body, "from-google") {
		t.Fatalf("google: %d %s", code, body)
	}
	got := take()
	if len(got) != 1 || got[0].path != "generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse" || got[0].key != "AIza-k" || got[0].auth != "" || gjson.GetBytes(got[0].body, "model").Exists() {
		t.Fatalf("google asked %+v", got)
	}

	mu.Lock()
	refuse = true
	mu.Unlock()
	if code, _ := ask(); code == 200 {
		t.Fatalf("google's 401 answered 200")
	}
	for _, a := range take() {
		if a.auth != "" || a.key != "AIza-k" {
			t.Fatalf("google's 401 asked again as %+v", a)
		}
	}
}

// A relay's Gemini TTS model, behind no OpenAI-style API, is asked on
// the relay's generateContent as #9764's requests are: the model in the
// body too, the key as a Bearer token once x-goog-api-key is refused.
func TestGeminiSpeechAtRelay(t *testing.T) {
	fresh(t)
	provider.ForgetGeminiBearers()
	t.Cleanup(provider.ForgetGeminiBearers)
	if err := provider.Save(provider.Provider{ID: "gm", Name: "GMI", Gemini: "https://gmi.example/v1beta", Key: "gmi-key", Models: []string{"gemini-2.5-flash-preview-tts"}}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []gmiAsk
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, gmiAsk{r.URL.String(), r.Header.Get("x-goog-api-key"), r.Header.Get("Authorization"), b})
		mu.Unlock()
		json := http.Header{"Content-Type": {"application/json"}}
		switch {
		case r.URL.Host != "gmi.example":
			return nil, io.ErrUnexpectedEOF
		case r.Header.Get("Authorization") != "Bearer gmi-key":
			return &http.Response{StatusCode: 401, Header: json, Body: io.NopCloser(strings.NewReader(`{"error":"missing_token"}`))}, nil
		case gjson.GetBytes(b, "model").String() != "gemini-2.5-flash-preview-tts":
			return &http.Response{StatusCode: 400, Header: json, Body: io.NopCloser(strings.NewReader(`{"error":"Missing model"}`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: json, Body: io.NopCloser(strings.NewReader(geminiSpoken))}, nil
	})}
	code, h, got := postSpeech(t, s, "/v1/audio/speech", `{"model":"gm/gemini-2.5-flash-preview-tts","input":"hi","response_format":"pcm"}`)
	if code != 200 || h.Get("Content-Type") != "audio/pcm" {
		t.Fatalf("%d %q %s", code, h.Get("Content-Type"), got)
	}
	mu.Lock()
	defer mu.Unlock()
	const at = "https://gmi.example/v1beta/models/gemini-2.5-flash-preview-tts:generateContent"
	if len(seen) != 2 || seen[0].path != at || seen[0].key != "gmi-key" || seen[0].auth != "" || seen[1].path != at || seen[1].key != "" || seen[1].auth != "Bearer gmi-key" {
		t.Fatalf("asked %+v", seen)
	}
}
