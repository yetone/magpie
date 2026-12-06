package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// @CNSA0422 on X: a browser translator sent a page's text through a
// Hunyuan translation plugin; a name in it was masked, and the note about
// placeholders came back translated in the page. A translator works on
// the user's message, as that plugin does (it translates the last user
// message and reads the system message only for the target language), so
// the note never goes in it: the vendor gets the user's text as masked,
// the note in the instructions, and the reply puts the value back with no
// note in it. Both a key's provider and a plugin's.
func TestTranslatorGetsNoNote(t *testing.T) {
	var mu sync.Mutex
	var got []byte
	// a translator: it answers the last user message's text
	translator := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = b
		mu.Unlock()
		var text string
		for _, m := range gjson.GetBytes(b, "messages").Array() {
			if m.Get("role").String() != "user" {
				continue
			}
			c := m.Get("content")
			text = c.String()
			if c.IsArray() {
				text = ""
				for _, p := range c.Array() {
					text += p.Get("text").String()
				}
			}
		}
		if gjson.GetBytes(b, "stream").Bool() {
			chunk, _ := json.Marshal(map[string]any{"id": "c", "object": "chat.completion.chunk", "model": "m", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}}})
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+string(chunk)+"\n\ndata: [DONE]\n\n")
			return
		}
		reply, _ := json.Marshal(map[string]any{"id": "c", "object": "chat.completion", "model": "m", "choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}}, "usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 3}})
		w.Header().Set("Content-Type", "application/json")
		w.Write(reply)
	})
	const text = "Julien stayed there on one of his trips and shared his key " + unmaskedKey + " with us."
	check := func(t *testing.T, s *Server, model string) {
		t.Helper()
		for _, stream := range []bool{false, true} {
			req, _ := json.Marshal(map[string]any{"model": model, "stream": stream, "messages": []any{
				map[string]any{"role": "system", "content": "Translate the following text to Simplified Chinese."},
				map[string]any{"role": "user", "content": text},
			}})
			code, body := postJSON(t, s, "/v1/chat/completions", string(req))
			if code != 200 {
				t.Fatalf("stream %v: %d %s", stream, code, body)
			}
			mu.Lock()
			sent := got
			mu.Unlock()
			user := gjson.GetBytes(sent, `messages.#(role=="user").content`).String()
			if strings.Contains(user, unmaskedKey) || !strings.Contains(user, "{{API_KEY_") {
				t.Fatalf("stream %v: the value wasn't masked: %s", stream, sent)
			}
			if strings.Contains(user, placeholderNote) {
				t.Fatalf("stream %v: told inside the text to translate: %q", stream, user)
			}
			if sys := gjson.GetBytes(sent, `messages.#(role=="system").content`).String(); !strings.HasSuffix(sys, placeholderNote) {
				t.Fatalf("stream %v: not told in the instructions: %s", stream, sent)
			}
			if strings.Contains(body, "placeholders") || !strings.Contains(body, unmaskedKey) {
				t.Fatalf("stream %v: the reply isn't the text put back: %s", stream, body)
			}
		}
	}
	t.Run("key", func(t *testing.T) {
		fresh(t)
		up := httptest.NewServer(translator)
		defer up.Close()
		if err := provider.Save(provider.Provider{ID: "tr", Name: "Translator", Key: "k", Models: []string{"hy"}, Chat: up.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := settings.Save(settings.Settings{Redact: true}); err != nil {
			t.Fatal(err)
		}
		check(t, New(), "tr/hy")
	})
	t.Run("plugin", func(t *testing.T) {
		bun := testenv.Bun(t)
		fresh(t)
		t.Setenv("MAGPIE_BUN", bun)
		t.Cleanup(plugin.Settle)
		up := testenv.FakeVendor(t, translator)
		defer up.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
		if _, err := plugin.Add(ctx, abs); err != nil {
			t.Fatal(err)
		}
		if _, err := plugin.Providers(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := plugin.APIKey(ctx, "fakeco", 0, nil, "k1", plugin.NewAccount); err != nil {
			t.Fatal(err)
		}
		if err := settings.Save(settings.Settings{Redact: true}); err != nil {
			t.Fatal(err)
		}
		check(t, New(), "fakeco/fake-1")
	})
}
