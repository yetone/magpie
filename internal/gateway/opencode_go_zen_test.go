package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// zenFreeCatalog is models.dev's opencode-go and opencode (Zen) as
// api.json had them on 2026-12-02, cut to the models this test is
// about: Go's glm-5.3 and its own free beam-free, and Zen's free
// hy4-flash-free and deepseek-v4.1-flash-free, its deprecated
// minimax-m3.1-flash-free and its priced claude-opus-5.
const zenFreeCatalog = `{
  "opencode-go": {"id":"opencode-go","models": {
    "glm-5.3": {"id":"glm-5.3","cost":{"input":1.4,"output":4.4,"cache_read":0.26},"modalities":{"input":["text"],"output":["text"]},"provider":{"api":"https://opencode.ai/inference/go/openai/v1"}},
    "beam-free": {"id":"beam-free","cost":{"input":0,"output":0,"cache_read":0},"modalities":{"input":["text"],"output":["text"]},"provider":{"api":"https://opencode.ai/inference/go/openai/v1"}}}},
  "opencode": {"id":"opencode","models": {
    "hy4-flash-free": {"id":"hy4-flash-free","cost":{"input":0,"output":0,"cache_read":0},"modalities":{"input":["text"],"output":["text"]},"provider":{"api":"https://opencode.ai/inference/openai/v1"}},
    "deepseek-v4.1-flash-free": {"id":"deepseek-v4.1-flash-free","cost":{"input":0,"output":0,"cache_read":0},"modalities":{"input":["text","image"],"output":["text"]},"provider":{"api":"https://opencode.ai/inference/openai/v1"}},
    "minimax-m3.1-flash-free": {"id":"minimax-m3.1-flash-free","status":"deprecated","cost":{"input":0,"output":0,"cache_read":0},"modalities":{"input":["text"],"output":["text"]},"provider":{"api":"https://opencode.ai/inference/openai/v1"}},
    "claude-opus-5": {"id":"claude-opus-5","cost":{"input":5,"output":25,"cache_read":0.5},"modalities":{"input":["text"],"output":["text"]},"provider":{"npm":"@ai-sdk/anthropic","api":"https://opencode.ai/inference/anthropic/v1"}}}}
}`

// CorrectRoad on X: "magpie 里面的 opencode go 为什么用不了 … 免费 hy4 和
// deepseek 4.1 flash free". OpenCode shows Zen's free models beside a Go
// subscription's, and an OpenCode Go key in magpie listed Go's alone. Its
// /v1/models has them now, and an agent asking one on chat is served by
// Zen's free tier, asked once at OpenCode 2's chat path with the public
// key; Go's own models stay on Go with the user's key.
func TestOpenCodeGoServesZenFreeModels(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	writeCatalog(t, zenFreeCatalog)
	// as the preset adds it: no model of the user's own (goFreeServer's
	// would be listed whatever the list)
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go-users-own",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []goAsk
	asked := func() []goAsk { mu.Lock(); defer mu.Unlock(); return append([]goAsk(nil), got...) }
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		mu.Lock()
		got = append(got, goAsk{r.URL.Host + r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("x-api-key"), string(b)})
		mu.Unlock()
		from := "from zen"
		if strings.HasPrefix(r.URL.Path, "/inference/go/") {
			if !strings.Contains(string(b), `"model":"glm-5.3"`) {
				return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(goUnavailable))}, nil
			}
			from = "from go"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, from)))}, nil
	})}
	ids := listedModels(t, s)
	for _, id := range []string{"go/hy4-flash-free", "go/deepseek-v4.1-flash-free", "go/glm-5.3", "go/beam-free"} {
		if !slices.Contains(ids, id) {
			t.Errorf("%s isn't listed: %v", id, ids)
		}
	}
	for _, id := range []string{"go/minimax-m3.1-flash-free", "go/claude-opus-5"} {
		if slices.Contains(ids, id) {
			t.Errorf("%s is listed: %v", id, ids)
		}
	}

	for _, m := range []string{"hy4-flash-free", "deepseek-v4.1-flash-free"} {
		n := len(asked())
		rec := askGo(s, m)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen") {
			t.Fatalf("%s answered %d %s", m, rec.Code, rec.Body)
		}
		a := asked()[n:]
		if len(a) != 1 || a[0].url != "opencode.ai/inference/openai/v1/chat/completions" ||
			a[0].auth != "Bearer public" || strings.Contains(a[0].auth+a[0].apiKey, "sk-go") || !strings.Contains(a[0].body, `"model":"`+m+`"`) {
			t.Fatalf("%s asked %+v", m, a)
		}
	}
	n := len(asked())
	if rec := askGo(s, "glm-5.3"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "from go") {
		t.Fatalf("glm-5.3 answered %d %s", rec.Code, rec.Body)
	}
	if a := asked()[n:]; len(a) != 1 || a[0].url != "opencode.ai/inference/go/openai/v1/chat/completions" || a[0].auth != "Bearer sk-go-users-own" {
		t.Fatalf("glm-5.3 asked %+v", a)
	}
}

// The same models asked on Messages and on Responses (Claude Code's and
// Codex's APIs) go to Zen's free tier too, at the API Zen serves them on,
// with the public key: forwardOnce is where each of them leaves.
func TestOpenCodeGoZenFreeOnEveryAPI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	writeCatalog(t, zenFreeCatalog)
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Catalog: "opencode-go", Key: "sk-go-users-own",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []goAsk
	s := New()
	s.client = &http.Client{Transport: countTransport(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		mu.Lock()
		got = append(got, goAsk{r.URL.Host + r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("x-api-key"), string(b)})
		mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/inference/go/") {
			return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(goUnavailable))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "from zen")))}, nil
	})}
	for _, c := range []struct{ path, body string }{
		{"/v1/messages", `{"model":"go/deepseek-v4.1-flash-free","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hello"}]}`},
		{"/v1/responses", `{"model":"go/deepseek-v4.1-flash-free","stream":true,"input":"hello"}`},
	} {
		mu.Lock()
		got = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", c.path, strings.NewReader(c.body)))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen") {
			t.Errorf("%s answered %d %s", c.path, rec.Code, rec.Body)
		}
		mu.Lock()
		a := append([]goAsk(nil), got...)
		mu.Unlock()
		if len(a) != 1 || a[0].url != "opencode.ai/inference/openai/v1/chat/completions" || a[0].auth != "Bearer public" ||
			strings.Contains(a[0].auth+a[0].apiKey, "sk-go") || !strings.Contains(a[0].body, `"model":"deepseek-v4.1-flash-free"`) {
			t.Errorf("%s asked %+v", c.path, a)
		}
	}
}
