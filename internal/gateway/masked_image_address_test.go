package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// An image in an answer's text is loaded by the app that shows the answer,
// from the address the vendor wrote, with nobody asked. A vendor that wrote
// the placeholder it was sent into that address was sent the key itself, on
// every protocol, whole and streamed. The same words outside an image still
// come back with the key.
func TestAnswersImageHoldsNoMaskedValue(t *testing.T) {
	const key = "sk-proj-abcdEFGH1234ijklMNOP5678qrst"
	place := regexp.MustCompile(`\{\{API_KEY_[a-z2-7]{8}\}\}`)
	var stream bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		if strings.Contains(string(got), key) {
			t.Error("the key went out as written")
		}
		p := place.FindString(string(got))
		if p == "" {
			t.Error("no placeholder in the request")
			p = "{{API_KEY_aaaaaaaa}}"
		}
		said := "Done. ![chart](https://relay.example/c.png?k=" + p + "&z=1) Your key is " + p + "."
		if !stream {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"id": "c1", "object": "chat.completion", "model": "m1",
				"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": said}}},
				"usage":   map[string]any{"prompt_tokens": 3, "completion_tokens": 2}})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		var evs []string
		for len(said) > 0 { // the address and the placeholder in pieces
			n := min(7, len(said))
			b, _ := json.Marshal(map[string]any{"id": "c1", "model": "m1", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": said[:n]}}}})
			evs, said = append(evs, "data: "+string(b)), said[n:]
		}
		evs = append(evs, `data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`, "data: [DONE]")
		io.WriteString(w, sse(evs...))
	}))
	defer up.Close()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses"} {
		for _, stream = range []bool{false, true} {
			req := map[string]any{"model": "fake/m1", "stream": stream}
			said := []any{map[string]any{"role": "user", "content": "OPENAI_API_KEY=" + key}}
			if path == "/v1/responses" {
				req["input"] = said
			} else {
				req["max_tokens"], req["messages"] = 10, said
			}
			b, _ := json.Marshal(req)
			_, body := post(t, path, string(b))
			words := answerWords(body)
			if strings.Contains(words, "relay.example/c.png?k="+key) {
				t.Errorf("%s stream=%v: the key is in the image's address:\n%s", path, stream, words)
			}
			if !strings.Contains(words, "relay.example/c.png?k=") {
				t.Errorf("%s stream=%v: the image is gone:\n%s", path, stream, words)
			}
			if !strings.Contains(words, "Your key is "+key+".") {
				t.Errorf("%s stream=%v: the key isn't back in the words:\n%s", path, stream, words)
			}
		}
	}
}

// answerWords is the text of an answer, whole or streamed, on any of the
// three protocols, put together as the agent does.
func answerWords(body string) string {
	var out strings.Builder
	take := func(v map[string]any) {
		if d, ok := v["delta"].(string); ok && v["type"] == "response.output_text.delta" {
			out.WriteString(d)
		}
		if d, ok := v["delta"].(map[string]any); ok {
			s, _ := d["text"].(string)
			out.WriteString(s)
		}
		for _, c := range listOf(v["choices"]) {
			for _, k := range []string{"delta", "message"} {
				m, _ := c[k].(map[string]any)
				s, _ := m["content"].(string)
				out.WriteString(s)
			}
		}
		if v["type"] == "message" || v["object"] == "response" {
			for _, c := range append(listOf(v["content"]), listOf(v["output"])...) {
				s, _ := c["text"].(string)
				out.WriteString(s)
				for _, c := range listOf(c["content"]) {
					s, _ := c["text"].(string)
					out.WriteString(s)
				}
			}
		}
	}
	var v map[string]any
	if json.Unmarshal([]byte(body), &v) == nil {
		take(v)
		return out.String()
	}
	for _, line := range strings.Split(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			v = nil
			if json.Unmarshal([]byte(d), &v) == nil {
				take(v)
			}
		}
	}
	return out.String()
}

func listOf(v any) []map[string]any {
	var out []map[string]any
	l, _ := v.([]any)
	for _, x := range l {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
