package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// Pi 1.10 sends reasoning_effort none for off when its map lists none.
// Without the switch it sends low instead, and llama-server still thinks.
func TestLlamaCppChatTemplateEffort(t *testing.T) {
	fresh(t)
	var sent atomic.Value
	last := func() map[string]any {
		t.Helper()
		m, _ := sent.Swap(map[string]any(nil)).(map[string]any)
		if m == nil {
			t.Fatal("no Chat request received")
		}
		return m
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"qwen.gguf","owned_by":"llamacpp"}]}`)
		case "/props":
			fmt.Fprint(w, `{"model_alias":"qwen.gguf","chat_template_caps":{"supports_reasoning_effort":true,"reasoning_effort_levels":["low","high","xhigh"]},"chat_template":"{%- elif enable_thinking -%}{%- else -%}{%- set effort = 'off' -%}{%- endif -%}"}`)
		case "/v1/chat/completions":
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				http.Error(w, "bad request", 400)
				return
			}
			sent.Store(req)
			if req["stream"] == true {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, rhChatSSE)
			} else {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, rhChatJSON)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, id := range []string{"preset", "custom", "other", "manual"} {
		p := provider.Provider{ID: id, Name: id, Chat: srv.URL + "/v1", Key: "k", Models: []string{"qwen.gguf"}}
		if id == "preset" || id == "manual" {
			p.Preset = provider.LlamaCppPreset
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if id != "other" && id != "manual" {
			if _, err := p.Fetch(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
	}
	gw := New().Handler()
	levels := func(want string) {
		t.Helper()
		r := httptest.NewRecorder()
		gw.ServeHTTP(r, httptest.NewRequest("GET", "/v1/models", nil))
		m := gjson.Get(r.Body.String(), `data.#(id=="preset/qwen.gguf")`)
		if r.Code != 200 || !m.Get("reasoning").Bool() || m.Get("reasoning_levels").Raw != want {
			t.Errorf("/v1/models reasoning=%v levels=%s, want %s", m.Get("reasoning"), m.Get("reasoning_levels"), want)
		}
	}
	levels(`["none","low","high","xhigh"]`)
	ask := func(id, fields string) map[string]any {
		t.Helper()
		body := `{"model":"` + id + `/qwen.gguf","messages":[{"role":"user","content":"Hi"}]` + fields + `}`
		r := httptest.NewRecorder()
		gw.ServeHTTP(r, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if r.Code != 200 {
			t.Fatalf("%s: %d %s", body, r.Code, r.Body)
		}
		return last()
	}
	for _, id := range []string{"preset", "custom"} {
		for _, c := range []struct{ ask, want string }{{"none", "off"}, {"off", "off"}, {"low", "low"}, {"high", "high"}, {"xhigh", "xhigh"}, {"medium", "high"}} {
			got := ask(id, `,"reasoning_effort":"`+c.ask+`","chat_template_kwargs":{"preserve_reasoning":true}`)
			kw, _ := got["chat_template_kwargs"].(map[string]any)
			if kw["reasoning_effort"] != c.want || kw["enable_thinking"] != (c.want != "off") || kw["preserve_reasoning"] != true || got["reasoning_effort"] != nil {
				t.Errorf("%s %s: template %v, top effort %v", id, c.ask, kw, got["reasoning_effort"])
			}
		}
	}
	if got := ask("other", `,"reasoning_effort":"high"`); got["chat_template_kwargs"] != nil || got["reasoning_effort"] != "high" {
		t.Errorf("unrelated relay changed: %v", got)
	}
	if got := ask("preset", ""); got["chat_template_kwargs"] != nil {
		t.Errorf("overrode the server default: %v", got)
	}
	for _, fields := range []string{`,"reasoning_effort":"off"`, `,"reasoning":{"effort":"none"}`, `,"reasoning_effort":"none","chat_template_kwargs":{"enable_thinking":false}`} {
		got := ask("preset", fields)
		kw, _ := got["chat_template_kwargs"].(map[string]any)
		if kw["enable_thinking"] != false || kw["reasoning_effort"] != "off" || got["reasoning_effort"] != nil {
			t.Errorf("%s: not off: %v", fields, got)
		}
	}
	got := ask("preset", `,"reasoning_effort":"low","chat_template_kwargs":{"reasoning_effort":"high","preserve_reasoning":false}`)
	kw, _ := got["chat_template_kwargs"].(map[string]any)
	if kw["reasoning_effort"] != "high" || kw["preserve_reasoning"] != false || got["reasoning_effort"] != nil {
		t.Errorf("client's own template arguments changed: %v", got)
	}
	r := httptest.NewRecorder()
	gw.ServeHTTP(r, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"preset/qwen.gguf","input":"Hi","reasoning":{"effort":"none"},"stream":false}`)))
	kw, _ = last()["chat_template_kwargs"].(map[string]any)
	if r.Code != 200 || kw["enable_thinking"] != false || kw["reasoning_effort"] != "off" {
		t.Errorf("Responses to Chat: %d, template %v", r.Code, kw)
	}
	const ref = "preset/qwen.gguf"
	if err := provider.SetModelEfforts(ref, []string{"low", "high", "xhigh"}); err != nil {
		t.Fatal(err)
	}
	levels(`["low","high","xhigh"]`)
	got = ask("preset", `,"reasoning_effort":"none"`)
	kw, _ = got["chat_template_kwargs"].(map[string]any)
	if kw["enable_thinking"] != false || kw["reasoning_effort"] != "off" {
		t.Errorf("a narrower menu disabled the wire switch: %v", got)
	}
	if err := provider.SetModelEfforts(ref, nil); err != nil {
		t.Fatal(err)
	}
	levels(`["none","low","high","xhigh"]`)
	override := "none,low,high"
	if err := provider.SetModelSpec(ref, provider.SpecChange{ReasoningOverride: &override}); err != nil {
		t.Fatal(err)
	}
	levels(`["none","low","high"]`)
	got = ask("preset", `,"reasoning_effort":"xhigh"`)
	kw, _ = got["chat_template_kwargs"].(map[string]any)
	if kw["reasoning_effort"] != "high" {
		t.Errorf("model override ignored: %v", got)
	}
	if err := provider.SetModelEfforts("manual/qwen.gguf", []string{"none", "low", "high"}); err != nil {
		t.Fatal(err)
	}
	got = ask("manual", `,"reasoning_effort":"off"`)
	kw, _ = got["chat_template_kwargs"].(map[string]any)
	if kw["enable_thinking"] != false || kw["reasoning_effort"] != "off" {
		t.Errorf("manual levels without /props: %v", got)
	}
	if err := provider.SetModelReasonless(ref, true); err != nil {
		t.Fatal(err)
	}
	if got := ask("preset", `,"reasoning_effort":"high"`); got["chat_template_kwargs"] != nil || got["reasoning_effort"] != nil {
		t.Errorf("added reasoning to a reasonless model: %v", got)
	}
}
