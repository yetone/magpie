package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// goUnavailable is what OpenCode Go answered on 2026-11-02 to a model it
// doesn't serve (deepseek-v4.1-flash-free, Zen's), the same on its chat
// and Messages APIs, before it looked at the key.
const goUnavailable = `{"type":"error","error":{"type":"api_error","message":"Upstream request failed: Model is unavailable."}}`

type goAsk struct{ url, auth, apiKey, body string }

// streamFor is a stream saying text in the shape of the API path is on.
func streamFor(path, text string) string {
	if strings.HasSuffix(path, "/chat/completions") {
		return chatSSE(text, "", "")
	}
	return anthropicSSE(text)
}

// goFreeServer is a gateway whose provider go is OpenCode Go as the preset
// adds it, with a Go key, listing the models given; Go answers
// goUnavailable to every model but those in serves, and Zen's free tier
// answers zen (status, then body) to everything, a stream saying "from
// zen" when the status is 200.
func goFreeServer(t *testing.T, models, serves []string, zenStatus int, zenRefusal string) (*Server, func() []goAsk) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Key: "sk-go-users-own",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic,
		Models: models}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var asked []goAsk
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		mu.Lock()
		asked = append(asked, goAsk{r.URL.Host + r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("x-api-key"), string(b)})
		mu.Unlock()
		model := ""
		for _, m := range models {
			if strings.Contains(string(b), `"model":"`+m+`"`) {
				model = m
			}
		}
		if strings.HasPrefix(r.URL.Path, "/inference/go/") {
			for _, m := range serves {
				if m == model {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
						Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "from go")))}, nil
				}
			}
			return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(goUnavailable))}, nil
		}
		if zenStatus < 300 {
			return &http.Response{StatusCode: zenStatus, Header: http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "from zen")))}, nil
		}
		return &http.Response{StatusCode: zenStatus, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(zenRefusal))}, nil
	})}
	return s, func() []goAsk { mu.Lock(); defer mu.Unlock(); return append([]goAsk(nil), asked...) }
}

func goClaudeAsk(s *Server, model string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(
		`{"model":"`+model+`","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}],`+claudeTools+`}`))
	req.RemoteAddr = "127.0.0.1:51000" // an agent on this computer
	req.Header.Set("anthropic-version", "2023-06-01")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// 51bit.eth's case: Claude Code asking one of Zen's free models on an
// OpenCode Go provider. Go answers "Model is unavailable"; the request is
// asked again at Zen's free tier, where OpenCode asks it, with the user's
// key as OpenCode holding it sends it, and Claude Code gets Zen's reply.
func TestOpenCodeGoFreeModelAskedAtZen(t *testing.T) {
	s, asked := goFreeServer(t, []string{"deepseek-v4.1-flash-free"}, nil, 200, "")
	rec := goClaudeAsk(s, "go/deepseek-v4.1-flash-free")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	a := asked()
	// on the API Go was asked on, at Zen's free tier
	want := map[string]string{"opencode.ai/inference/go/anthropic/v1/messages": "opencode.ai/inference/anthropic/v1/messages",
		"opencode.ai/inference/go/openai/v1/chat/completions": "opencode.ai/inference/openai/v1/chat/completions"}
	if len(a) != 2 || want[a[0].url] == "" || a[1].url != want[a[0].url] {
		t.Fatalf("asked %+v", a)
	}
	z := a[1]
	if z.auth != "Bearer sk-go-users-own" || z.apiKey != "" && z.apiKey != "sk-go-users-own" {
		t.Fatalf("Zen asked with %+v", z)
	}
}

// A free model Go serves itself stays on Go, asked once, with the Go key.
func TestOpenCodeGoOwnFreeModelStaysOnGo(t *testing.T) {
	s, asked := goFreeServer(t, []string{"beam-free"}, []string{"beam-free"}, 500, `{"error":{"message":"zen asked"}}`)
	rec := goClaudeAsk(s, "go/beam-free")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from go") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if a := asked(); len(a) != 1 || !strings.HasPrefix(a[0].url, "opencode.ai/inference/go/") {
		t.Fatalf("asked %+v", a)
	}
}

// Refused at Zen too, the refusal says what both said and where the model
// is served; a paid model Go doesn't serve isn't asked at Zen at all, and
// its refusal says to pick one of Go's.
func TestOpenCodeGoUnavailableSaysWhere(t *testing.T) {
	s, asked := goFreeServer(t, []string{"glm-5-free", "claude-opus-5"}, nil, 400,
		`{"error":{"type":"server_error","message":"Upstream request failed: Model is unavailable."}}`)
	rec := goClaudeAsk(s, "go/glm-5-free")
	body := rec.Body.String()
	if rec.Code < 400 || !strings.Contains(body, "OpenCode Go doesn't serve glm-5-free") || !strings.Contains(body, "OpenCode Zen provider, which needs no key") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	n := len(asked())
	rec = goClaudeAsk(s, "go/claude-opus-5")
	body = rec.Body.String()
	if rec.Code < 400 || !strings.Contains(body, "OpenCode Go doesn't serve claude-opus-5: pick a model the OpenCode Go provider lists") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	for _, a := range asked()[n:] {
		if !strings.HasPrefix(a.url, "opencode.ai/inference/go/") {
			t.Fatalf("a paid model asked at %s", a.url)
		}
	}
}

// A free model Go lists itself is asked at Go, with the Go key, as
// OpenCode asks it there: OpenCode's own system message for the
// opencode-go provider in front of Claude Code's, and OpenCode's tools
// (CorrectRoad on X: magpie's free requests were told apart from
// OpenCode's on the same account). withtee on X saw the environment
// block's "Prefer /tmp/opencode" said back when it was added alone; it
// now goes inside OpenCode's whole message. A free model Go lists but
// doesn't serve is asked at Zen after Go's refusal, with the same
// message, and a paid model of Go's gets nothing of OpenCode's in its
// body.
func TestOpenCodeGoOwnFreeModelAsOpenCodeAsksIt(t *testing.T) {
	s, asked := goFreeServer(t, []string{"beam-free", "glm-5-free", "kimi-k3"}, []string{"beam-free", "kimi-k3"}, 200, "")
	writeCatalog(t, `{"opencode-go":{"models":{"beam-free":{"id":"beam-free","name":"Beam Free","cost":{"input":0,"output":0}},"kimi-k3":{"id":"kimi-k3","cost":{"input":1,"output":4}}}}}`)
	if rec := goClaudeAsk(s, "go/beam-free"); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	a := asked()
	if len(a) != 1 || !strings.HasPrefix(a[0].url, "opencode.ai/inference/go/") || !strings.Contains(a[0].auth+a[0].apiKey, "sk-go-users-own") {
		t.Fatalf("asked %+v", a)
	}
	sys := systemOf(t, a[0].body)
	for _, want := range []string{"You are an AI agent running in OpenCode", "- Name: Beam Free\n- Provider ID: opencode-go\n- Model ID: beam-free\n", "<env>"} {
		if !strings.Contains(sys, want) {
			t.Fatalf("Go's own free model's system lacks %q: %.300q", want, sys)
		}
	}
	if !strings.Contains(a[0].body, provider.OpenCodeStub) {
		t.Fatalf("Go's own free model wasn't offered OpenCode's tools: %.300s", a[0].body)
	}
	if rec := goClaudeAsk(s, "go/glm-5-free"); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	a = asked()
	// The block names OpenCode's folder in the system's temporary folder,
	// as OpenCode does: /tmp/opencode only where that is /tmp (Linux), on
	// macOS under /private/var/folders, on Windows under AppData (#7117).
	tmp := os.TempDir()
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = real
	}
	prefer, _ := json.Marshal("Prefer " + filepath.Join(tmp, "opencode") + " over generic system temporary directories such as /tmp")
	if len(a) != 3 || !strings.Contains(a[2].body, strings.Trim(string(prefer), `"`)) || !strings.Contains(a[2].body, provider.OpenCodeStub) ||
		!strings.Contains(systemOf(t, a[2].body), "\n- Model ID: glm-5-free\n") {
		t.Fatalf("Zen's free model at Zen: %+v", a)
	}
	n := len(a)
	if rec := goClaudeAsk(s, "go/kimi-k3"); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	a = asked()[n:]
	if len(a) != 1 || strings.Contains(a[0].body, "running in OpenCode") || strings.Contains(a[0].body, provider.OpenCodeStub) {
		t.Fatalf("a paid model of Go's got OpenCode's body: %+v", a)
	}
}

// systemOf is the system prompt of the JSON request body b.
func systemOf(t *testing.T, b string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(b), &m); err != nil {
		t.Fatalf("%v: %.200s", err, b)
	}
	return systemText(m)
}
