package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
)

// A model's name longer than any vendor's is refused by every route that
// takes one, before it is looked up, and isn't said back: the lookup of the
// names near it cost its length times the catalog's, on a core, for whoever
// had a gateway key.
func TestEveryRouteBoundsAModelsName(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	skydiveOn(t)
	h := New().Handler()
	long := strings.Repeat("a1-", 20<<10)
	form := func(path string, file string) *http.Request {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		w.WriteField("model", long)
		w.WriteField("prompt", "hi")
		f, _ := w.CreateFormFile(file, "a.png")
		io.WriteString(f, "\x89PNG\r\n\x1a\n")
		w.Close()
		r := httptest.NewRequest("POST", path, &b)
		r.Header.Set("Content-Type", w.FormDataContentType())
		return r
	}
	asked := func(path, body string) *http.Request {
		r := httptest.NewRequest("POST", path, strings.NewReader(strings.ReplaceAll(body, "LONG", long)))
		r.Header.Set("Content-Type", "application/json")
		return r
	}
	socket := httptest.NewRequest("GET", "/v1/realtime?model="+long, nil)
	for k, v := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="} {
		socket.Header.Set(k, v)
	}
	const msgs = `"messages":[{"role":"user","content":"hi"}]`
	for what, r := range map[string]*http.Request{
		"chat":               asked("/v1/chat/completions", `{"model":"LONG",`+msgs+`}`),
		"messages":           asked("/v1/messages", `{"max_tokens":8,"model":"LONG",`+msgs+`}`),
		"count_tokens":       asked("/v1/messages/count_tokens", `{"model":"LONG",`+msgs+`}`),
		"responses":          asked("/v1/responses", `{"model":"LONG","input":"hi"}`),
		"compact":            asked("/v1/responses/compact", `{"model":"LONG","input":"hi"}`),
		"generateContent":    asked("/v1beta/models/"+long+":generateContent", `{"contents":[{"parts":[{"text":"hi"}]}]}`),
		"interactions":       asked(interactionsPath, `{"model":"LONG","input":"hi"}`),
		"embeddings":         asked("/v1/embeddings", `{"model":"LONG","input":"hi"}`),
		"embeddings, Model":  asked("/v1/embeddings", `{"Model":"LONG","input":"hi"}`),
		"embeddings, spaced": asked("/v1/embeddings", ` {"input":"hi", "model" : "\u0061LONG" }`),
		"rerank":             asked("/v1/rerank", `{"model":"LONG","query":"hi","documents":["a"]}`),
		"decisions":          asked("/v1/decisions", `{"model":"LONG","input":"hi"}`),
		"System One":         asked("/v1/systemone", `{"model":"LONG","input":"hi"}`),
		"speech":             asked("/v1/audio/speech", `{"model":"LONG","input":"hi","voice":"a"}`),
		"transcription":      form("/v1/audio/transcriptions", "file"),
		"translation":        form("/v1/audio/translations", "file"),
		"image":              asked("/v1/images/generations", `{"model":"LONG","prompt":"hi"}`),
		"image edit":         asked("/v1/images/edits", `{"model":"LONG","prompt":"hi"}`),
		"image edit, a form": form("/v1/images/edits", "image"),
		"video":              asked("/v1/videos", `{"model":"LONG","prompt":"hi"}`),
		"video, a form":      form("/v1/videos", "input_reference"),
		"Codex's search":     asked("/v1"+AlphaSearchPath, `{"model":"LONG","query":"hi"}`),
		"Skydive":            asked("/v1/realtime/sd", `{"sdp":"v=0","session":{"model":"LONG"}}`),
		"Ollama's chat":      asked("/api/chat", `{"model":"LONG",`+msgs+`}`),
		"Ollama's show":      asked("/api/show", `{"model":"LONG"}`),
		"Ollama's show, old": asked("/api/show", `{"name":"LONG"}`),
		"a model's own page": httptest.NewRequest("GET", "/v1/models/"+long, nil),
		"realtime":           socket,
	} {
		t.Run(what, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if body := w.Body.String(); w.Code != 400 || len(body) > 1<<10 || !strings.Contains(body, "name has at most") {
				t.Errorf("%d, %d bytes: %.200s", w.Code, len(body), body)
			}
		})
	}

	// one as long as may be is looked up as any other
	w := httptest.NewRecorder()
	h.ServeHTTP(w, asked("/v1/embeddings", `{"model":"`+strings.Repeat("m", budget.NameMost)+`","input":"hi"}`))
	if w.Code != 404 {
		t.Errorf("a name of the most bytes: %d %.200s", w.Code, w.Body)
	}
}

// The model an agent names for the image tool is held to the same length,
// and isn't said back to it.
func TestMediaToolBoundsAModelsName(t *testing.T) {
	s, e := easeled(t)
	t.Cleanup(s.imageStore.running.Wait)
	h := lanGuard(s.Handler())
	long := strings.Repeat("a1-", 20<<10)
	for _, asked := range []string{long, "art/" + long} {
		m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateImageTool, map[string]any{"prompt": "a magpie", "model": asked})))
		if b, _ := json.Marshal(m); !m.Result.IsError || len(b) > 1<<10 || !strings.Contains(string(b), "name has at most") {
			t.Errorf("a name of %d bytes: %d bytes: %.300s", len(asked), len(b), b)
		}
	}
	if len(e.got("/v1/images/generations"))+len(e.got("/v1/chat/completions")) != 0 {
		t.Error("something was drawn")
	}
}

// A limited key's request is held at its model's price before any route
// has it, and what a name was priced at is kept: the name is measured
// first. A spent key shows which came first, and that no row keeps it.
func TestKeyLimitBoundsAModelsName(t *testing.T) {
	fresh(t)
	budget.Forget()
	pinLimitClock(t)
	limitedUpstream(t, 0)
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 700, Cost: 1000})
	h := New().Handler()
	call := func(path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for range 2 {
		if w := call("/v1/chat/completions", chatReq); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	if w := call("/v1/chat/completions", chatReq); w.Code != 429 {
		t.Fatal("the key isn't spent:", w.Code, w.Body)
	}
	long := strings.Repeat("a1-", 20<<10)
	for path, body := range map[string]string{
		"/v1/chat/completions":                        strings.Replace(chatReq, `"model":"`, `"model":"`+long, 1),
		"/v1/embeddings":                              `{"model":"` + long + `","input":"hi"}`,
		"/v1beta/models/" + long + ":generateContent": `{"contents":[{"parts":[{"text":"hi"}]}]}`,
	} {
		w := call(path, body)
		if got := w.Body.String(); w.Code != 400 || len(got) > 1<<10 || !strings.Contains(got, "name has at most") {
			t.Errorf("%.30s: %d, %d bytes: %.200s", path, w.Code, len(got), got)
		}
		if n := len(lastUsage(t).Requested); n > budget.NameMost {
			t.Errorf("%.30s: a usage row keeps a name of %d bytes", path, n)
		}
	}
}
