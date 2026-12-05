package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// llama.cpp's llama-server (github.com/ggml-org/llama.cpp, tools/server)
// listens on 9931 since v0.7.0 (common/common.h; 8080 before), serves Chat
// at /v1 and Anthropic Messages at /v1/messages, and asks no key unless
// started with --api-key, so it is a NoKey local preset beside Ollama. Its
// /v1/responses drops custom tools (server-chat.cpp's
// server_chat_convert_responses_tools logs "unsupported Responses tool type
// 'custom' skipped" and goes on), so the preset has no Responses: Codex's
// apply_patch goes through magpie's Chat translation instead of vanishing.
// Its System One API (/v1/systemone) is the same server's, at /v1 (#9009).
func TestLlamaCppPreset(t *testing.T) {
	pr := Preset(LlamaCppPreset)
	if pr == nil {
		t.Fatal("no llamacpp preset")
	}
	if pr.Kind != KindLocal || !pr.NoKey || pr.KeysURL != "" {
		t.Fatalf("kind/noKey/keysURL: %q %v %q", pr.Kind, pr.NoKey, pr.KeysURL)
	}
	if pr.Chat != "http://localhost:9931/v1" || pr.Anthropic != "http://localhost:9931" || pr.Responses != "" || pr.Decide != "http://localhost:9931/v1" {
		t.Fatalf("endpoints: chat %q anthropic %q responses %q decide %q", pr.Chat, pr.Anthropic, pr.Responses, pr.Decide)
	}
	// its Docker image and builds before v0.7.0 listen on 8080
	at, err := AtAddress(*pr, "localhost:8080")
	if err != nil || at.Chat != "http://localhost:8080/v1" || at.Anthropic != "http://localhost:8080" || at.Decide != "http://localhost:8080/v1" {
		t.Fatalf("at address: %q %q %q %v", at.Chat, at.Anthropic, at.Decide, err)
	}
	p, err := FromPreset(LlamaCppPreset)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "llamacpp" || p.Preset != "llamacpp" || p.Icon != "llamacpp" || p.Name != "llama.cpp" {
		t.Fatalf("from preset: %+v", p)
	}
}

// llama-server's /v1/models, as llama-server 1.1.1 (build 12977) answered it
// for one GGUF: an Ollama-shaped "models" list beside OpenAI's "data", whose
// id is the -m file name (or --alias). magpie reads the model from it, asked
// with no key at all.
func TestLlamaCppModels(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	body, err := os.ReadFile("testdata/llamacpp-server-1.1.1-models.json")
	if err != nil {
		t.Fatal(err)
	}
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"))
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(body)
	}))
	defer srv.Close()
	p, err := FromPreset(LlamaCppPreset)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AtAddress(srv.URL); err != nil {
		t.Fatal(err)
	}
	models, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "qwen.gguf" {
		t.Fatalf("models: %+v", models)
	}
	if len(auth) == 0 {
		t.Fatal("the server was never asked")
	}
	for _, h := range auth {
		if h != "" {
			t.Fatalf("asked with a key: %q", auth)
		}
	}
}
