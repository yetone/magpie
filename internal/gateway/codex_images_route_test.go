package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// imageCall is one images call an upstream was sent.
type imageCall struct {
	path, model string
	head        http.Header
}

// imageUpstream stands in for a provider's API, or the ChatGPT backend:
// it answers a turn and draws, and notes each images call.
type imageUpstream struct {
	mu    sync.Mutex
	calls []imageCall
}

func (u *imageUpstream) got() []imageCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]imageCall(nil), u.calls...)
}

func (u *imageUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(r.URL.Path, "/responses") {
		io.WriteString(w, `{"id":"resp-test","object":"response","status":"completed","model":"text","output":[{"type":"message","id":"msg-test","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`)
		return
	}
	u.mu.Lock()
	u.calls = append(u.calls, imageCall{r.URL.Path, modelOf(b), r.Header.Clone()})
	u.mu.Unlock()
	io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
}

// codexImagesSetup signs Codex in to ChatGPT, with the backend faked, and
// saves a relay reached with a key whose list has images, the ones named.
func codexImagesSetup(t *testing.T, images ...string) (chatgpt, relay *imageUpstream) {
	t.Helper()
	codexSignedIn(t)
	chatgpt, relay = &imageUpstream{}, &imageUpstream{}
	cg := httptest.NewServer(chatgpt)
	t.Cleanup(cg.Close)
	was := provider.CodexBase
	provider.CodexBase = cg.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	up := httptest.NewServer(relay)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "relay", Name: "Relay", Responses: up.URL + "/v1", Key: "relay-key"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	models := []catalog.Model{{ID: "text"}}
	for _, m := range images {
		models = append(models, catalog.Model{ID: m, Draws: true})
	}
	if err := catalog.SaveLive("relay", p.Responses, models); err != nil {
		t.Fatal(err)
	}
	return chatgpt, relay
}

func setCodexImages(t *testing.T, v string) {
	t.Helper()
	st := settings.Load()
	st.CodexImages = v
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// codexBackendCall is a request of Codex's at /backend-api/codex, signed
// in to ChatGPT, as Codex CLI sends it.
func codexBackendCall(t *testing.T, s *Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, CodexPath+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "codex_cli_rs/0.130.0 (Mac OS 26.2.0; arm64)")
	r.Header.Set("originator", "codex_cli_rs")
	r.Header.Set("Authorization", "Bearer chatgpt-token")
	r.Header.Set("chatgpt-account-id", "acct-1")
	r.Header.Set("session-id", "session-1")
	r.Header.Set("x-codex-image-turn-id", "turn-1")
	r.Header.Set("x-codex-imagegen-request-id", "req-1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

// codexRelayTurn is a turn of Codex's on the relay's model, turn-1 of
// session-1.
func codexRelayTurn(t *testing.T, s *Server) {
	t.Helper()
	metadata, _ := json.Marshal(map[string]string{"turn_id": "turn-1", "thread_source": "user"})
	body, _ := json.Marshal(map[string]any{"model": "relay/text", "input": "hi", "client_metadata": map[string]string{"x-codex-turn-metadata": string(metadata)}})
	if w := codexBackendCall(t, s, "/responses", string(body)); w.Code != 200 {
		t.Fatalf("turn: %d %s", w.Code, w.Body)
	}
}

const codexImageAsk = `{"model":"gpt-image-2","prompt":"a magpie","image":"data:image/png;base64,iVBORw0KGgo="}`

// Unset, Codex's image tool draws on the ChatGPT accounts as before, its
// turn on a relay with an image model or not (kaitalinq on Discord).
func TestCodexImagesStayOnChatGPTByDefault(t *testing.T) {
	chatgpt, relay := codexImagesSetup(t, "gpt-image-2")
	s := New()
	codexRelayTurn(t, s)
	for _, path := range []string{"/images/generations", "/images/edits"} {
		if w := codexBackendCall(t, s, path, codexImageAsk); w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if n := len(relay.got()); n != 0 {
		t.Fatalf("the relay was sent %d images calls with nothing set", n)
	}
	if got := chatgpt.got(); len(got) != 2 || got[0].path != "/backend-api/codex/images/generations" || got[1].path != "/backend-api/codex/images/edits" {
		t.Fatalf("ChatGPT was sent %+v", got)
	}
}

// Same as the session: the call goes to the provider the turn went to, at
// its own API as Codex sent it, both paths: Codex's User-Agent and
// headers, the relay's key, never the ChatGPT token or account id. The
// ChatGPT accounts aren't asked.
func TestCodexImagesFollowTheTurnsProvider(t *testing.T) {
	chatgpt, relay := codexImagesSetup(t, "gpt-image-2")
	setCodexImages(t, settings.CodexImagesSession)
	s := New()
	codexRelayTurn(t, s)
	for _, path := range []string{"/images/generations", "/images/edits"} {
		w := codexBackendCall(t, s, path, codexImageAsk)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"b64_json"`) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if n := len(chatgpt.got()); n != 0 {
		t.Fatalf("ChatGPT was still sent %d images calls", n)
	}
	got := relay.got()
	if len(got) != 2 || got[0].path != "/v1/images/generations" || got[1].path != "/v1/images/edits" {
		t.Fatalf("the relay was sent %+v", got)
	}
	for _, c := range got {
		if c.model != "gpt-image-2" {
			t.Errorf("%s: model %q", c.path, c.model)
		}
		if a := c.head.Get("Authorization"); a != "Bearer relay-key" {
			t.Errorf("%s: Authorization %q, want the relay's key", c.path, a)
		}
		if v := c.head.Get("chatgpt-account-id"); v != "" {
			t.Errorf("%s: the ChatGPT account id went to the relay: %q", c.path, v)
		}
		if ua := c.head.Get("User-Agent"); !strings.HasPrefix(ua, "codex_cli_rs/") {
			t.Errorf("%s: User-Agent %q, want Codex's", c.path, ua)
		}
		for k, want := range map[string]string{"Originator": "codex_cli_rs", "Session-Id": "session-1", "X-Codex-Image-Turn-Id": "turn-1", "X-Codex-Imagegen-Request-Id": "req-1"} {
			if v := c.head.Get(k); v != want {
				t.Errorf("%s: %s %q, want %q", c.path, k, v, want)
			}
		}
		for k, vs := range c.head {
			for _, v := range vs {
				if strings.Contains(v, "chatgpt-token") {
					t.Errorf("%s: the ChatGPT token went to the relay in %s", c.path, k)
				}
			}
		}
	}
}

// The model is mapped as drawingModel maps it: a relay that lists GPT
// Image under a namespace is asked by its own name.
func TestCodexImagesMapTheModel(t *testing.T) {
	_, relay := codexImagesSetup(t, "openai/gpt-image-2")
	setCodexImages(t, settings.CodexImagesSession)
	s := New()
	codexRelayTurn(t, s)
	if w := codexBackendCall(t, s, "/images/generations", codexImageAsk); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := relay.got(); len(got) != 1 || got[0].model != "openai/gpt-image-2" {
		t.Fatalf("the relay was sent %+v", got)
	}
}

// An image model picked: every call draws with it, whatever Codex named,
// the relay's own name (the reporter's gpt-image-2.6-sunburst).
func TestCodexImagesOnThePickedModel(t *testing.T) {
	chatgpt, relay := codexImagesSetup(t, "gpt-image-2.6-sunburst")
	setCodexImages(t, "relay/gpt-image-2.6-sunburst")
	s := New()
	for _, path := range []string{"/images/generations", "/images/edits"} {
		if w := codexBackendCall(t, s, path, codexImageAsk); w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	got := relay.got()
	if len(got) != 2 || got[0].model != "gpt-image-2.6-sunburst" || got[1].path != "/v1/images/edits" || len(chatgpt.got()) != 0 {
		t.Fatalf("the relay was sent %+v, ChatGPT %d", got, len(chatgpt.got()))
	}
}

// Same as the session, with a turn's provider that has no image model:
// the ChatGPT accounts draw, as before, and the log says why.
func TestCodexImagesFallBackWithoutAnImageModel(t *testing.T) {
	chatgpt, relay := codexImagesSetup(t)
	setCodexImages(t, settings.CodexImagesSession)
	l := catchLog(t)
	s := New()
	codexRelayTurn(t, s)
	if w := codexBackendCall(t, s, "/images/generations", codexImageAsk); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(relay.got()) != 0 || len(chatgpt.got()) != 1 {
		t.Fatalf("relay %d, ChatGPT %d", len(relay.got()), len(chatgpt.got()))
	}
	if !strings.Contains(l.String(), "codex images: the conversation's provider Relay has no image model gpt-image-2; drawn on the ChatGPT accounts as before") {
		t.Fatalf("log: %s", l)
	}
}

// Codex reads b64_json without asking for a response_format. A caller
// restricted to one model goes through the images API even on a keyed relay.
func TestCodexImagesInlineRelayURLs(t *testing.T) {
	s, px := relayed(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"created":1,"data":[{"url":"http://files.test/bird.png"}]}`)
	})
	px.files["/bird.png"] = pngBytes
	const model = "relay/gpt-image-2.5-sunburst"
	setCodexImages(t, model)
	who := access.Identity{Models: []string{model}}
	for _, path := range []string{"/images/generations", "/images/edits"} {
		body := `{"model":"gpt-image-2","prompt":"a magpie"}`
		if path == "/images/edits" {
			body = codexImageAsk
		}
		r := httptest.NewRequest(http.MethodPost, CodexPath+path, nil)
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(access.WithIdentity(r.Context(), who))
		w := httptest.NewRecorder()
		if !s.codexDrawsWhereSet(w, r, path, []byte(body)) {
			t.Fatalf("%s: did not route to the relay", path)
		}
		var answer fetchedAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != 200 || len(answer.Data) != 1 || answer.Data[0].B64 != base64.StdEncoding.EncodeToString(pngBytes) {
			t.Errorf("%s: %d %.300s", path, w.Code, w.Body.String())
		}
	}
}

// A relay reached with a key is sent the call at its own API, so its answer
// came back as it was: an image by URL alone, which Codex can't read
// (xiaoxiaofeihh on X). It is fetched there too.
func TestCodexImagesNativeRelayURLs(t *testing.T) {
	var answer string
	code := 200
	s, px := relayed(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, answer)
	})
	px.files["/bird.png"] = pngBytes
	px.files["/page.html"] = []byte("<!doctype html><p>gone</p>")
	setCodexImages(t, "relay/gpt-image-2.5-sunburst")
	b64 := base64.StdEncoding.EncodeToString(pngBytes)
	long := strings.Repeat("QUJD", 40<<10)
	const ask, byURL = `{"model":"gpt-image-2","prompt":"a magpie"}`, `{"created":1,"data":[{"url":"http://files.test/bird.png"}]}`
	for _, c := range []struct {
		name, ask, answer string
		code              int
		want              []string // the images; nil: the answer as it came
	}{
		{"by URL", ask, byURL, 200, []string{b64}},
		{"by URL, an empty b64_json beside it", ask, `{"created":1,"data":[{"b64_json":"","url":"http://files.test/bird.png"},{"b64_json":null,"url":"http://files.test/bird.png"}]}`, 200, []string{b64, b64}},
		{"a data URL", ask, `{"created":1,"data":[{"url":"data:image/png;base64,` + long + `"}]}`, 200, []string{long}},
		{"the image itself", ask, `{"created": 1, "data": [{"b64_json": "` + b64 + `"}]}`, 200, nil},
		{"a long image itself", ask, `{"created": 1, "data": [{"b64_json": "` + long + `", "url": ""}]}`, 200, nil},
		{"asked for a URL", `{"model":"gpt-image-2","prompt":"a magpie","response_format":"url"}`, byURL, 200, nil},
		{"can't be fetched", ask, `{"created":1,"data":[{"url":"http://files.test/none.png"}]}`, 200, nil},
		{"not an image", ask, `{"created":1,"data":[{"url":"http://files.test/page.html"}]}`, 200, nil},
		{"a private address", ask, `{"created":1,"data":[{"url":"http://127.0.0.1:9/bird.png"}]}`, 200, nil},
		{"refused", ask, `{"error":{"message":"no such size"}}`, 400, nil},
	} {
		for _, path := range []string{"/images/generations", "/images/edits"} {
			t.Run(c.name+path, func(t *testing.T) {
				answer, code = c.answer, c.code
				w := codexBackendCall(t, s, path, c.ask)
				if w.Code != c.code {
					t.Fatalf("%d %.300s", w.Code, w.Body.String())
				}
				if c.want == nil {
					if w.Body.String() != c.answer {
						t.Fatalf("not as it came: %.300s", w.Body.String())
					}
					return
				}
				var a fetchedAnswer
				if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || len(a.Data) != len(c.want) {
					t.Fatalf("%v %.300s", err, w.Body.String())
				}
				for i, d := range a.Data {
					if d.B64 != c.want[i] || d.URL != "" {
						t.Fatalf("image %d: %.300s", i, w.Body.String())
					}
				}
			})
		}
	}
}
