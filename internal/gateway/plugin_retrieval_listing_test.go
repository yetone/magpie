package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// #10417: a plugin's embedding and rerank models give no text, so its chat
// list leaves them out (pluginTalks); they are listed where clients look
// for each API (/v1/models?kind=embedding,rerank, the provider editor and
// an agent's lists, all through RetrievalModels), each with its kind, and
// stay out of the chat list.
func TestPluginEmbeddingAndRerankModelsListed(t *testing.T) {
	plugin.UseCached(nil)
	setup(t, provider.Chat, &fake{t: t})
	defer plugin.ListInBackground(plugin.ListInBackground(false))
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(settings.Dir(), "plugins.json"), map[string]any{"plugins": []map[string]any{{"spec": "dumate-auth"}}})
	write(filepath.Join(settings.Dir(), "plugin-auth.json"), map[string]any{"dumate": map[string]any{"type": "api", "key": "k-dumate"}})
	plugin.Cached()
	models := []plugin.Model{
		// as a plugin lists embedding and rerank only: capabilities.output
		// says no to text (OutputsSaid, no Outputs)
		{ID: "openai/text-embedding-3-small", Name: "Text Embedding 3 Small", OutputsSaid: true, NPM: "@ai-sdk/openai-compatible", URL: "https://dumate.invalid/v1"},
		{ID: "qwen/qwen3-rerank", Name: "Qwen3 Rerank", OutputsSaid: true, NPM: "@ai-sdk/openai-compatible", URL: "https://dumate.invalid/v1"},
		{ID: "glm-53", Name: "GLM 5.3", Outputs: []string{"text"}, OutputsSaid: true, NPM: "@ai-sdk/openai-compatible", URL: "https://dumate.invalid/v1"},
		{ID: "a-quiet-elder", Name: "Quiet"},
	}
	plugin.UseCached([]plugin.Provider{{ID: "dumate", Spec: "dumate-auth", Name: "Dumate",
		NPM: "@ai-sdk/openai-compatible", API: "https://dumate.invalid/v1",
		Methods: []plugin.Method{{Type: "api", Label: "API key"}}, Models: models}})
	t.Cleanup(func() { plugin.UseCached(nil) })

	h := New().Handler()
	list := func(q string) map[string]string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models"+q, nil))
		if rec.Code != 200 {
			t.Fatalf("/v1/models%s: %d %s", q, rec.Code, rec.Body.String())
		}
		var got struct {
			Data []struct {
				ID   string `json:"id"`
				Kind string `json:"kind"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		out := map[string]string{}
		for _, m := range got.Data {
			out[m.ID] = m.Kind
		}
		return out
	}
	want := map[string]string{
		"dumate/openai/text-embedding-3-small": "embedding",
		"dumate/qwen/qwen3-rerank":             "rerank",
	}
	got := list("?kind=embedding,rerank")
	for id, kind := range want {
		if got[id] != kind {
			t.Errorf("?kind=embedding,rerank: %s is %q, want %q: %v", id, got[id], kind, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("?kind=embedding,rerank lists %d models, want %d: %v", len(got), len(want), got)
	}
	if got := list("?kind=embedding"); len(got) != 1 || got["dumate/openai/text-embedding-3-small"] != "embedding" {
		t.Errorf("?kind=embedding: %v", got)
	}
	if got := list("?kind=rerank"); len(got) != 1 || got["dumate/qwen/qwen3-rerank"] != "rerank" {
		t.Errorf("?kind=rerank: %v", got)
	}
	// the chat list still leaves them out
	for id, kind := range list("") {
		if strings.HasPrefix(id, "dumate/openai/text-embedding") || strings.HasPrefix(id, "dumate/qwen/qwen3-rerank") {
			t.Errorf("default /v1/models lists %s (%s)", id, kind)
		}
	}

	// and a route group, magpie's own for a model or a bare id takes them
	// as that kind's, never as the other's (servesKind)
	p, err := provider.Find("dumate")
	if err != nil {
		t.Fatal(err)
	}
	for id, kind := range want {
		model := strings.TrimPrefix(id, "dumate/")
		for _, k := range []string{"embedding", "rerank"} {
			if got := servesKind(k)(*p, model); got != (k == kind) {
				t.Errorf("servesKind(%s) of %s is %v", k, id, got)
			}
		}
	}
	if servesKind("embedding")(*p, "glm-53") {
		t.Error("a chat model is taken for an embedding one")
	}
}
