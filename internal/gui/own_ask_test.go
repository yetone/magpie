package gui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// ownAskUp is a vendor's fake that records each request's path and body
// and answers with reply(path, body).
type ownAskUp struct {
	mu     sync.Mutex
	paths  []string
	bodies []map[string]any
}

func (u *ownAskUp) server(t *testing.T, reply func(path string, body map[string]any) string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		u.mu.Lock()
		u.paths = append(u.paths, r.URL.Path)
		u.bodies = append(u.bodies, body)
		u.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, reply(r.URL.Path, body))
	}))
	t.Cleanup(s.Close)
	return s
}

func (u *ownAskUp) take() ([]string, []map[string]any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	p, b := u.paths, u.bodies
	u.paths, u.bodies = nil, nil
	return p, b
}

func chatReply(text, finish string) string {
	b, _ := json.Marshal(map[string]any{"id": "c1", "object": "chat.completion", "model": "m",
		"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": text}, "finish_reason": finish}},
		"usage":   map[string]any{"prompt_tokens": 9, "completion_tokens": 3, "total_tokens": 12}})
	return string(b)
}

func pickTranslate(t *testing.T, v string) {
	t.Helper()
	st := settings.Load()
	st.Translate = v
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
}

// Timzevk on X: the listings' translation went to a Chat Completions
// provider added by its address as Anthropic's Messages, which the
// gateway translated to Chat with a prompt_cache_key the vendor's own
// clients never send, and the vendor answered every one 400 while a
// client's own Chat request got 200. magpie's own ask now goes in the
// API the provider is asked the model on, relayed as written: Chat to a
// Chat provider, Responses to a Responses one, Messages to Anthropic's.
func TestOwnAskInTheProvidersAPI(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	up := u.server(t, func(path string, body map[string]any) string {
		switch {
		case strings.HasSuffix(path, "/chat/completions"):
			return chatReply("<think>\nthe user wants Chinese\n</think>\n\n[\"读取 PDF。\"]", "stop")
		case strings.HasSuffix(path, "/responses"):
			b, _ := json.Marshal(map[string]any{"id": "r1", "object": "response", "status": "completed", "model": body["model"],
				"output": []map[string]any{
					{"type": "reasoning", "id": "rs1", "summary": []any{}},
					{"type": "message", "id": "m1", "role": "assistant", "status": "completed", "content": []map[string]any{{"type": "output_text", "text": "[\"读取 PDF。\"]", "annotations": []any{}}}}},
				"usage": map[string]any{"input_tokens": 9, "output_tokens": 3, "total_tokens": 12}})
			return string(b)
		}
		return `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"[\"读取 PDF。\"]"}],"stop_reason":"end_turn","usage":{"input_tokens":9,"output_tokens":3}}`
	})
	for _, p := range []provider.Provider{
		{ID: "idx", Name: "Index", Chat: up.URL + "/v1", Models: []string{"Index-Translate-35B-A3B"}, Key: "k"},
		{ID: "resp", Name: "Resp", Responses: up.URL + "/v1", Models: []string{"r-model"}, Key: "k"},
		{ID: "anth", Name: "Anth", Anthropic: up.URL, Models: []string{"a-model"}, Key: "k"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	gw := served.Load()

	for _, c := range []struct {
		model, path string
		proto       provider.Protocol
	}{
		{"idx/Index-Translate-35B-A3B", "/v1/chat/completions", provider.Chat},
		{"resp/r-model", "/v1/responses", provider.Responses},
		{"anth/a-model", "/v1/messages", provider.Anthropic},
	} {
		if got := gw.AskProtocol(c.model); got != c.proto {
			t.Fatalf("%s asked on %s, want %s", c.model, got, c.proto)
		}
		pickTranslate(t, c.model)
		reply, err := translateAbout(context.Background(), "SYS", "USER")
		if err != nil || reply != `["读取 PDF。"]` {
			t.Fatalf("%s: %q %v", c.model, reply, err)
		}
		paths, bodies := u.take()
		if len(paths) != 1 || paths[0] != c.path {
			t.Fatalf("%s went to %q, want %s", c.model, paths, c.path)
		}
		b := bodies[0]
		if _, ok := b["prompt_cache_key"]; ok {
			t.Fatalf("%s was sent a prompt_cache_key its own clients don't send: %v", c.model, b)
		}
		raw, _ := json.Marshal(b)
		switch c.proto {
		case provider.Chat:
			msgs, _ := b["messages"].([]any)
			if len(msgs) != 2 || !strings.Contains(string(raw), `"content":"SYS","role":"system"`) || !strings.Contains(string(raw), `"content":"USER","role":"user"`) {
				t.Fatalf("chat body %s", raw)
			}
		case provider.Responses:
			if b["instructions"] != "SYS" || !strings.Contains(string(raw), `"USER"`) {
				t.Fatalf("responses body %s", raw)
			}
		case provider.Anthropic:
			if b["system"] == nil || !strings.Contains(string(raw), `"USER"`) {
				t.Fatalf("messages body %s", raw)
			}
		}
	}
}

// A Chat reply cut at its length with nothing said, from a model whose
// levels aren't known, is asked again with room for its reasoning, as a
// Messages one was (with no level sent: none is known to go).
func TestOwnAskChatCutIsAskedAgain(t *testing.T) {
	sandboxHome(t)
	var u ownAskUp
	n := 0
	up := u.server(t, func(path string, body map[string]any) string {
		n++
		if n == 1 {
			return chatReply("", "length")
		}
		return chatReply("done", "stop")
	})
	if err := provider.Save(provider.Provider{ID: "idx", Name: "Index", Chat: up.URL + "/v1", Models: []string{"m"}, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	got, err := completeAs(served.Load(), gateway.OwnAgent, "", context.Background(), "idx/m", "", "s", "u")
	if err != nil || got != "done" {
		t.Fatalf("%q %v", got, err)
	}
	_, bodies := u.take()
	if len(bodies) != 2 || bodies[0]["max_tokens"] != float64(distillReplyLimit) || bodies[1]["max_tokens"] != float64(8192) {
		t.Fatalf("asked %v", bodies)
	}
}

// Timzevk on X: the model the listings are translated with is picked in
// Settings › Models (settings.Translate), over memory's and Image
// recognition's; a pick magpie can't find any more is passed over for
// the automatic one, and Off shows the listings as written, what was
// translated before too.
func TestTranslatePickedInSettings(t *testing.T) {
	sandboxHome(t)
	translateYes(t)
	var u ownAskUp
	up := u.server(t, func(path string, body map[string]any) string {
		return `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"[\"读取 PDF。\"]"}],"stop_reason":"end_turn","usage":{"input_tokens":9,"output_tokens":3}}`
	})
	if err := provider.Save(provider.Provider{ID: "tr", Name: "TR", Anthropic: up.URL, Models: []string{"eye", "reader", "translator"}, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("tr", up.URL, []catalog.Model{{ID: "eye", Images: true}}); err != nil {
		t.Fatal(err)
	}
	prev := served.Swap(gateway.New())
	t.Cleanup(func() { served.Store(prev) })
	if _, err := memdistill.Set(true, "tr/reader"); err != nil {
		t.Fatal(err)
	}
	sentTo := func(what string) string {
		t.Helper()
		if _, err := translateAbout(context.Background(), "s", "u"); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		_, bodies := u.take()
		if len(bodies) != 1 {
			t.Fatalf("%s: asked %v", what, bodies)
		}
		return bodies[0]["model"].(string)
	}
	if got := sentTo("nothing picked"); got != "reader" {
		t.Fatalf("nothing picked: sent to %q, want memory's reader", got)
	}
	pickTranslate(t, "tr/translator")
	if got := sentTo("picked"); got != "translator" {
		t.Fatalf("picked: sent to %q, want translator", got)
	}
	pickTranslate(t, "gone/translator")
	if got := sentTo("pick gone"); got != "reader" {
		t.Fatalf("pick gone: sent to %q, want the automatic reader", got)
	}
	if got := translateMissing("gone/translator"); got != "gone/translator" {
		t.Fatalf("missing %q", got)
	}

	// translated once, then turned off: nothing asked, nothing shown
	post := func() []string {
		t.Helper()
		rec := httptest.NewRecorder()
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/market/translate",
			strings.NewReader(`{"lang":"zh","items":[{"name":"pdf","text":"Reads PDFs."}]}`)))
		var out struct{ Texts []string }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out.Texts
	}
	pickTranslate(t, "tr/translator")
	if got := post(); len(got) != 1 || got[0] != "读取 PDF。" {
		t.Fatalf("translated: %q", got)
	}
	u.take()
	pickTranslate(t, "off")
	if _, err := translateAbout(context.Background(), "s", "u"); !errors.Is(err, library.ErrNoModel) {
		t.Fatalf("off: %v", err)
	}
	if got := post(); len(got) != 1 || got[0] != "" {
		t.Fatalf("off: shown %q", got)
	}
	if paths, _ := u.take(); len(paths) != 0 {
		t.Fatalf("off: asked %q", paths)
	}

	// another page's save, which doesn't send it, keeps the pick
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"theme":"dark","lang":"en"}`)))
	if rec.Code != http.StatusOK || settings.Load().Translate != "off" {
		t.Fatalf("%d: translate %q after another save", rec.Code, settings.Load().Translate)
	}

	st := settings.Load()
	st.Translate = "nonsense"
	if err := settings.Save(st); err == nil {
		t.Fatal("a translation model that isn't a model's id was saved")
	}
}
