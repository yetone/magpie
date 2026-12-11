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
)

// splitRelay is a gateway that lists its models as "<provider>/<model>"
// but serves its Gemini API at /models/<model> alone, the provider named
// in X-Model-Provider-Id; asked by the whole name it answers 401
// (bestforestdz on X). It records each request's URI and header. A 401
// to the key in x-goog-api-key is asked once more with it as a Bearer
// token (#9764), which this relay refuses too; that ask isn't recorded.
type splitRelay struct {
	mu     sync.Mutex
	uris   []string
	provs  []string
	has    []bool
	bearer []string // the URIs asked again as a Bearer token
	srv    *httptest.Server
}

func newSplitRelay(t *testing.T, want string) *splitRelay {
	t.Helper()
	noRests()
	t.Cleanup(noRests)
	sr := &splitRelay{}
	sr.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		_, has := r.Header["X-Model-Provider-Id"]
		if r.Header.Get("Authorization") != "" {
			sr.mu.Lock()
			sr.bearer = append(sr.bearer, r.RequestURI)
			sr.mu.Unlock()
			http.Error(w, `{"error":{"code":401,"message":"model not found for this key"}}`, http.StatusUnauthorized)
			return
		}
		sr.mu.Lock()
		sr.uris = append(sr.uris, r.RequestURI)
		sr.provs = append(sr.provs, r.Header.Get("X-Model-Provider-Id"))
		sr.has = append(sr.has, has)
		sr.mu.Unlock()
		if r.RequestURI != want {
			http.Error(w, `{"error":{"code":401,"message":"model not found for this key"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"split ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":2,"totalTokenCount":5}}`,
		))
	}))
	t.Cleanup(sr.srv.Close)
	return sr
}

func (sr *splitRelay) seen() ([]string, []string, []bool) {
	sr.mu.Lock()
	defer sr.mu.Unlock()
	return append([]string(nil), sr.uris...), append([]string(nil), sr.provs...), append([]bool(nil), sr.has...)
}

// ${modelProvider} in a Gemini provider's header is the part of the
// model's name before its first "/", and the URL then names the rest of
// it alone: on a Claude client's request (translated) and on a Gemini
// client's (relayed as it is).
func TestGeminiModelSplitAtItsProvider(t *testing.T) {
	for _, c := range []struct{ name, path, body string }{
		{"translated", "/v1/messages", `{"model":"relay/google/gemini-3-pro","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"gemini client", "/v1beta/models/relay/google/gemini-3-pro:streamGenerateContent?alt=sse", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			sr := newSplitRelay(t, "/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse")
			if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Gemini: sr.srv.URL + "/v1beta", Models: []string{"google/gemini-3-pro"},
				Headers: map[string]string{"X-Model-Provider-Id": "${modelProvider}", "X-Model": "${modelName}"}}); err != nil {
				t.Fatal(err)
			}
			code, body := post(t, c.path, c.body)
			uris, provs, _ := sr.seen()
			if code != 200 || !strings.Contains(body, "split ok") {
				t.Fatalf("status %d, asked %v: %s", code, uris, body)
			}
			if len(uris) != 1 || provs[0] != "google" {
				t.Errorf("asked %v with X-Model-Provider-Id %q, want google", uris, provs)
			}
		})
	}
}

// A provider's own model header does the same for that model alone: its
// other models keep the whole name in the URL, slash and all (#6695).
func TestGeminiModelSplitByAModelsHeader(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	sr := newSplitRelay(t, "/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse")
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Gemini: sr.srv.URL + "/v1beta", Models: []string{"google/gemini-3-pro", "example/model-demo"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelHeaders("relay/google/gemini-3-pro", map[string]string{"X-Model-Provider-Id": "${modelProvider}"}); err != nil {
		t.Fatal(err)
	}
	ask := func(model string) {
		t.Helper()
		post(t, "/v1/messages", `{"model":"relay/`+model+`","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	}
	ask("google/gemini-3-pro")
	ask("example/model-demo")
	uris, provs, has := sr.seen()
	want := []string{"/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse", "/v1beta/models/example/model-demo:streamGenerateContent?alt=sse"}
	if len(uris) != 2 || uris[0] != want[0] || uris[1] != want[1] {
		t.Fatalf("asked %v, want %v", uris, want)
	}
	if provs[0] != "google" || has[1] {
		t.Errorf("X-Model-Provider-Id %q, sent on the other model %v", provs, has)
	}
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.bearer) != 1 || sr.bearer[0] != want[1] {
		t.Errorf("asked again as a Bearer token %v, want the refused %s alone", sr.bearer, want[1])
	}
}

// Without ${modelProvider} the URL keeps the whole name, a ${modelName}
// header notwithstanding; a name with no "/" has no provider, so the
// header is left out, never sent empty or as the literal placeholder.
func TestGeminiModelKeptWholeWithoutItsProvider(t *testing.T) {
	for _, c := range []struct {
		name, model, uri string
		head             map[string]string
	}{
		{"no provider placeholder", "example/model-demo", "/v1beta/models/example/model-demo:streamGenerateContent?alt=sse", map[string]string{"X-Model": "${modelName}"}},
		{"no slash in the name", "gemini-3-pro", "/v1beta/models/gemini-3-pro:streamGenerateContent?alt=sse", map[string]string{"X-Model-Provider-Id": "${modelProvider}"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			sr := newSplitRelay(t, c.uri)
			if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Gemini: sr.srv.URL + "/v1beta", Models: []string{c.model}, Headers: c.head}); err != nil {
				t.Fatal(err)
			}
			code, body := post(t, "/v1/messages", `{"model":"relay/`+c.model+`","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
			uris, _, has := sr.seen()
			if code != 200 || len(uris) != 1 {
				t.Fatalf("status %d, asked %v: %s", code, uris, body)
			}
			if has[0] {
				t.Error("X-Model-Provider-Id sent for a name with no provider")
			}
		})
	}
}

// On any other API the model goes out under its whole name, as before;
// only the headers carry its parts.
func TestModelPartsLeaveOtherAPIsName(t *testing.T) {
	f := &fake{t: t, reply: chatReply}
	setup(t, provider.Chat, f)
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	p.Models = append(p.Models, "google/gemini-3-pro")
	p.Headers = map[string]string{"X-Model-Provider-Id": "${modelProvider}", "X-Model": "${modelName}"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	code, body := post(t, "/v1/chat/completions", `{"model":"fake/google/gemini-3-pro","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	if got := gjson.GetBytes(f.got, "model").String(); got != "google/gemini-3-pro" {
		t.Errorf("model %q, want the whole name", got)
	}
	if f.head.Get("X-Model-Provider-Id") != "google" || f.head.Get("X-Model") != "gemini-3-pro" {
		t.Errorf("headers %q %q", f.head.Get("X-Model-Provider-Id"), f.head.Get("X-Model"))
	}
}
