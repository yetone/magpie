package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// 南京最清纯 on Discord, after v0.1.6106 gave Alma magpie's embedding
// models: Alma's Memory asked /v1/embeddings for "qwen-cn/<embedding
// model>", the id magpie had handed it, and was told magpie knew no such
// model, did it mean custom/qwen4-max, a chat model. Qwen (China) set to
// Select none serves no chat model, yet its embedding and rerank models
// are listed (/v1/models?kind=, EmbeddingModelsFor) and the resolver
// turned the id away. Every model a list of an API's models shows is
// served on that API's route, whatever the provider's chat picks; and a
// model that is gone is told the models of that API to pick instead.
func TestEveryListedRetrievalModelIsServed(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var asked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			var b struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			asked = append(asked, b.Model)
			mu.Unlock()
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.5,0.25]}],"results":[{"index":0,"relevance_score":0.9}],"model":"`+b.Model+`","usage":{"prompt_tokens":1,"total_tokens":1}}`)
			return
		}
		io.WriteString(w, `{"object":"list","data":[`+
			`{"id":"qwen3.7-max","object":"model"},`+
			`{"id":"text-embedding-v4","object":"model"},`+
			`{"id":"qwen3-text-embedding","object":"model"},`+
			`{"id":"gte-rerank-v2","object":"model"}]}`)
	}))
	defer up.Close()
	// the reporter's: Qwen (China) kept for its embedding models alone
	// (Select none); a relay with a chat model picked; the chat models
	// the 404 named, from a custom provider
	saveFetched(t, provider.Provider{ID: "qwen-cn", Name: "Qwen (China)", Chat: up.URL + "/v1", Key: "k", NoModels: true})
	saveFetched(t, provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "k", Models: []string{"qwen3.7-max"}})
	if err := provider.Save(provider.Provider{ID: "custom", Name: "Custom", Chat: "https://custom.invalid/v1", Key: "k", Models: []string{"qwen4-max", "gm-54"}}); err != nil {
		t.Fatal(err)
	}
	s := New()

	handed := map[string]bool{}
	for _, m := range EmbeddingModelsFor("alma") {
		handed[m.ID] = true
	}
	for _, want := range []string{"qwen-cn/text-embedding-v4", "qwen-cn/qwen3-text-embedding", "relay/text-embedding-v4"} {
		if !handed[want] {
			t.Fatalf("Alma isn't handed %s: %v", want, handed)
		}
	}
	for _, c := range []struct{ kind, path, body string }{
		{catalog.ServesEmbedding, "/v1/embeddings", `"input":"hi"`},
		{catalog.ServesRerank, "/v1/rerank", `"query":"q","documents":["a"]`},
	} {
		listed := retrievalObjects(httptest.NewRequest("GET", "/v1/models?kind="+c.kind, nil), c.kind)
		if len(listed) == 0 {
			t.Fatalf("?kind=%s lists none", c.kind)
		}
		for _, o := range listed {
			id := o["id"].(string)
			_, model, _ := strings.Cut(id, "/")
			mu.Lock()
			asked = nil
			mu.Unlock()
			code, raw := postRetrieval(t, s, c.path, `{"model":"`+id+`",`+c.body+`}`)
			mu.Lock()
			got := strings.Join(asked, " ")
			mu.Unlock()
			if code != 200 || got != model {
				t.Errorf("%s %s, as ?kind=%s lists it: %d, upstream asked %q: %s", c.path, id, c.kind, code, got, raw)
			}
		}
	}
	// by its bare id too, as a preset plan's is
	if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen3-text-embedding","input":"hi"}`); code != 200 {
		t.Errorf("bare qwen3-text-embedding: %d %s", code, raw)
	}
	// Select none still serves no chat model
	if code, raw := postRetrieval(t, s, "/v1/chat/completions", `{"model":"qwen-cn/qwen3.7-max","messages":[{"role":"user","content":"hi"}]}`); code == 200 {
		t.Errorf("Select none served a chat model: %s", raw)
	}

	// a choice kept from before, now gone: the embedding models to pick,
	// not the chat models
	code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"qwen-cn/qwen3-text-embedding-gone","input":"hi"}`)
	if code != 404 || !strings.Contains(raw, "did you mean qwen-cn/qwen3-text-embedding") || !strings.Contains(raw, "relay/text-embedding-v4") || strings.Contains(raw, "custom/qwen4-max") || strings.Contains(raw, "relay/qwen3.7-max") {
		t.Errorf("a gone embedding model: %d %s", code, raw)
	}
}

// With no embedding model anywhere, a request for one is told how to get
// one, not the chat models.
func TestNoEmbeddingModelSaysHowToGetOne(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "custom", Name: "Custom", Chat: "https://custom.invalid/v1", Key: "k", Models: []string{"qwen4-max"}}); err != nil {
		t.Fatal(err)
	}
	code, raw := postRetrieval(t, New(), "/v1/embeddings", `{"model":"qwen-cn/text-embedding-v4","input":"hi"}`)
	if code != 404 || !strings.Contains(raw, "magpie serves no embedding model now") || strings.Contains(raw, "custom/qwen4-max") {
		t.Errorf("%d %s", code, raw)
	}
}
