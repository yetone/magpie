package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/access"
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

// Both discovery paths follow the provider keys that can serve the
// embedding request (#9957).
func TestEmbeddingModelsFollowGoogleKeyProtocol(t *testing.T) {
	const modelID = "models/gemini-embedding-2"
	const model = "google/" + modelID
	for _, tc := range []struct {
		name           string
		keys           []provider.KeyAccount
		chatOmitsModel bool
		listed         bool
	}{
		{name: "Gemini only"},
		{name: "compatible key is off", keys: []provider.KeyAccount{{Key: "chat-key", Protocol: provider.Chat, Off: true}}},
		{name: "compatible key is on", keys: []provider.KeyAccount{{Key: "chat-key", Protocol: provider.Chat}}, listed: true},
		{name: "model listed to Gemini key only", keys: []provider.KeyAccount{{Key: "chat-key", Protocol: provider.Chat}}, chatOmitsModel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			var posts atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					posts.Add(1)
				}
				switch r.URL.Path {
				case "/v1beta/models":
					io.WriteString(w, `{"models":[{"name":"models/gemini-embedding-2","supportedGenerationMethods":["embedContent"]}]}`)
				case "/v1beta/openai/models":
					io.WriteString(w, `{"object":"list","data":[{"id":"models/gemini-embedding-2","object":"model"}]}`)
				case "/v1beta/openai/embeddings":
					if r.Header.Get("Authorization") != "Bearer chat-key" {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.5,-0.25]}],"model":"models/gemini-embedding-2","usage":{"prompt_tokens":1,"total_tokens":1}}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer up.Close()
			p, err := provider.FromPreset("google")
			if err != nil {
				t.Fatal(err)
			}
			p.Chat, p.Gemini = up.URL+"/v1beta/openai", up.URL+"/v1beta"
			p.Key, p.KeyProtocol, p.Keys = "gemini-key", provider.Gemini, tc.keys
			saveFetched(t, p)
			if tc.chatOmitsModel {
				models := []catalog.Model{
					{ID: modelID, Serves: catalog.ServesEmbedding, Keys: []string{provider.KeyID("gemini-key")}},
					{ID: "gemini-2.5-flash", Keys: []string{provider.KeyID("chat-key")}},
				}
				if err := catalog.SaveLive(p.ID, p.Chat, models); err != nil {
					t.Fatal(err)
				}
			}
			s := New()

			code, _, raw := asKey(t, s.Handler(), "", "GET", "/v1/models?kind=embedding", "")
			if code != http.StatusOK || strings.Contains(string(raw), `"id":"`+model+`"`) != tc.listed {
				t.Errorf("GET embedding models (want %s listed = %t): %d %s", model, tc.listed, code, raw)
			}
			models := EmbeddingModelsFor("alma")
			if slices.ContainsFunc(models, func(e EmbeddingModel) bool { return e.ID == model }) != tc.listed {
				t.Errorf("Alma embedding models (want %s listed = %t): %v", model, tc.listed, models)
			}

			request := `{"model":"` + model + `","input":"hi"}`
			code, body := postRetrieval(t, s, "/v1/embeddings", request)
			if !tc.listed {
				if code != http.StatusBadRequest || !strings.Contains(body, "restricted to the gemini protocol") || posts.Load() != 0 {
					t.Errorf("Gemini-only key: %d %s, upstream POSTs %d", code, body, posts.Load())
				}
				return
			}
			if code != http.StatusOK || !strings.Contains(body, `"embedding":[0.5,-0.25]`) || posts.Load() != 1 {
				t.Errorf("compatible key: %d %s, upstream POSTs %d", code, body, posts.Load())
			}

			keys, secrets := newCaller(t, "Gemini only")
			if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{"google/" + provider.KeyID("gemini-key")}}); err != nil {
				t.Fatal(err)
			}
			code, _, raw = asKey(t, s.Handler(), secrets[0], "GET", "/v1/models?kind=embedding", "")
			if code != http.StatusOK || strings.Contains(string(raw), `"id":"`+model+`"`) {
				t.Errorf("list for caller held to Gemini key: %d %s", code, raw)
			}
			code, _, raw = asKey(t, s.Handler(), secrets[0], "POST", "/v1/embeddings", request)
			if code != http.StatusBadRequest || !strings.Contains(string(raw), "restricted to the gemini protocol") || posts.Load() != 1 {
				t.Errorf("embedding for caller held to Gemini key: %d %s, upstream POSTs %d", code, raw, posts.Load())
			}
		})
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

// #10274: a custom OpenAI-compatible provider configured with only a Responses
// base URL (baseAPI=responses, no separate Chat URL) advertises its embedding
// and rerank models and serves /v1/embeddings and /v1/rerank at that base URL.
// A key explicitly restricted to the Responses protocol stays blocked (#9957).
func TestResponsesOnlyProviderServesEmbeddings(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var hits []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"object":"list","data":[`+
				`{"id":"gpt-5.4","object":"model"},`+
				`{"id":"text-embedding-3-small","object":"model"},`+
				`{"id":"text-embedding-3-large","object":"model"},`+
				`{"id":"text-embedding-ada-002","object":"model"},`+
				`{"id":"bge-reranker-v2-m3","object":"model"}]}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer resp-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var b struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		hits = append(hits, r.URL.Path+":"+b.Model)
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/embeddings":
			io.WriteString(w, `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[0.25,0.75]}],"model":"`+b.Model+`","usage":{"prompt_tokens":2,"total_tokens":2}}`)
		case "/v1/rerank":
			io.WriteString(w, `{"results":[{"index":0,"relevance_score":0.95}],"model":"`+b.Model+`","usage":{"total_tokens":2}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()

	saveFetched(t, provider.Provider{
		ID:        "resp-only",
		Name:      "RespOnly",
		Responses: up.URL + "/v1",
		BaseAPI:   "responses",
		Key:       "resp-key",
	})
	s := New()

	code, _, raw := asKey(t, s.Handler(), "", "GET", "/v1/models?kind=embedding", "")
	if code != http.StatusOK {
		t.Fatalf("GET /v1/models?kind=embedding: %d %s", code, raw)
	}
	for _, want := range []string{"resp-only/text-embedding-3-small", "resp-only/text-embedding-3-large", "resp-only/text-embedding-ada-002"} {
		if !strings.Contains(string(raw), `"id":"`+want+`"`) {
			t.Fatalf("catalog missing %s: %s", want, raw)
		}
	}
	alma := EmbeddingModelsFor("alma")
	if !slices.ContainsFunc(alma, func(e EmbeddingModel) bool { return e.ID == "resp-only/text-embedding-3-small" }) {
		t.Fatalf("Alma missing resp-only/text-embedding-3-small: %v", alma)
	}

	for _, id := range []string{"text-embedding-3-small", "text-embedding-3-large", "text-embedding-ada-002"} {
		code, body := postRetrieval(t, s, "/v1/embeddings", `{"model":"resp-only/`+id+`","input":["embedding check"]}`)
		if code != http.StatusOK || !strings.Contains(body, `"embedding":[0.25,0.75]`) {
			t.Errorf("POST /v1/embeddings %s: %d %s", id, code, body)
		}
	}
	if code, body := postRetrieval(t, s, "/v1/rerank", `{"model":"resp-only/bge-reranker-v2-m3","query":"q","documents":["a"]}`); code != http.StatusOK {
		t.Errorf("POST /v1/rerank: %d %s", code, body)
	}
	mu.Lock()
	gotHits := slices.Clone(hits)
	mu.Unlock()
	wantHits := []string{
		"/v1/embeddings:text-embedding-3-small",
		"/v1/embeddings:text-embedding-3-large",
		"/v1/embeddings:text-embedding-ada-002",
		"/v1/rerank:bge-reranker-v2-m3",
	}
	if !slices.Equal(gotHits, wantHits) {
		t.Errorf("upstream hits = %v, want %v", gotHits, wantHits)
	}

	// A key explicitly restricted to the Responses protocol stays blocked on
	// OpenAI-style embeddings (#9957), both in discovery and on POST.
	saveFetched(t, provider.Provider{
		ID:          "resp-restricted",
		Name:        "RespRestricted",
		Responses:   up.URL + "/v1",
		BaseAPI:     "responses",
		Key:         "resp-key",
		KeyProtocol: provider.Responses,
	})
	code, _, raw = asKey(t, s.Handler(), "", "GET", "/v1/models?kind=embedding", "")
	if code != http.StatusOK || strings.Contains(string(raw), `"id":"resp-restricted/`) {
		t.Errorf("restricted key should not be listed: %d %s", code, raw)
	}
	code, body := postRetrieval(t, s, "/v1/embeddings", `{"model":"resp-restricted/text-embedding-3-small","input":["embedding check"]}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "restricted to the responses protocol") {
		t.Errorf("restricted key POST /v1/embeddings: %d %s", code, body)
	}
}
