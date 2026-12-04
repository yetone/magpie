package gateway

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #8799 (chrisjian): /v1/embeddings for a Vertex AI Gemini embedding model
// was refused ("Google Vertex AI has no OpenAI-style API for /embeddings").
// It is asked on the model's own :embedContent, in the shape Google's SDK
// (python-genai) sends there, signed as Vertex AI's chat is, and the
// answer comes back as OpenAI's embeddings list.
func TestVertexGeminiEmbeddingsAskEmbedContent(t *testing.T) {
	v := &vertexUp{reply: func(int, map[string]any) (int, string) {
		return http.StatusOK, `{"embedding":{"values":[0.5,-0.25,0.125]},"usageMetadata":{"promptTokenCount":2}}`
	}}
	s := vertexServe(t, v, `{}`)
	post := func(body string) (int, string) {
		t.Helper()
		return postRetrieval(t, s, "/v1/embeddings", body)
	}

	for _, model := range []string{"gemini-embedding-2", "google/gemini-embedding-2", "gemini-embedding-001"} {
		code, raw := post(`{"model":"google-vertex/` + model + `","input":"hello","dimensions":3}`)
		if code != 200 {
			t.Fatalf("%s: %d %s", model, code, raw)
		}
		var got struct {
			Object string `json:"object"`
			Data   []struct {
				Index     int       `json:"index"`
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
			Usage struct {
				Prompt int `json:"prompt_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Object != "list" || len(got.Data) != 1 || len(got.Data[0].Embedding) != 3 || got.Data[0].Embedding[1] != -0.25 || got.Usage.Prompt != 2 {
			t.Fatalf("%s: answered %s", model, raw)
		}
		a := v.last(t)
		bare := strings.TrimPrefix(model, "google/")
		if want := "/v1/projects/proj-1/locations/global/publishers/google/models/" + bare + ":embedContent"; a.path != want {
			t.Fatalf("%s was asked at %s, want %s", model, a.path, want)
		}
		if a.auth != "Bearer ya29.vertex-test" {
			t.Fatalf("%s was signed %q", model, a.auth)
		}
		content, _ := a.body["content"].(map[string]any)
		parts, _ := content["parts"].([]any)
		cfg, _ := a.body["embedContentConfig"].(map[string]any)
		if len(parts) != 1 || parts[0].(map[string]any)["text"] != "hello" || cfg["outputDimensionality"] != float64(3) || len(a.body) != 2 {
			t.Fatalf("%s was sent %v; want content.parts [hello] and embedContentConfig.outputDimensionality 3 alone", model, a.body)
		}
	}

	// one text in a list, given back as base64 float32s, as OpenAI's SDKs
	// ask by default
	code, raw := post(`{"model":"google-vertex/gemini-embedding-2","input":["hello"],"encoding_format":"base64"}`)
	var got struct {
		Data []struct {
			Embedding string `json:"embedding"`
		} `json:"data"`
	}
	if code != 200 || json.Unmarshal([]byte(raw), &got) != nil || len(got.Data) != 1 {
		t.Fatalf("base64: %d %s", code, raw)
	}
	b, _ := base64.StdEncoding.DecodeString(got.Data[0].Embedding)
	if len(b) != 12 || math.Float32frombits(binary.LittleEndian.Uint32(b[4:])) != -0.25 {
		t.Fatalf("base64 embedding %q", got.Data[0].Embedding)
	}
	if a := v.last(t); a.body["embedContentConfig"] != nil {
		t.Fatalf("no dimensions asked, yet sent %v", a.body)
	}

	// what :embedContent can't take is turned away before Google is asked
	asked := len(v.asked)
	for _, body := range []string{
		`{"model":"google-vertex/gemini-embedding-2","input":["a","b"]}`,
		`{"model":"google-vertex/gemini-embedding-2","input":[1,2,3]}`,
		`{"model":"google-vertex/gemini-embedding-2","input":"  "}`,
		`{"model":"google-vertex/gemini-embedding-2","input":"a","dimensions":0}`,
	} {
		if code, raw := post(body); code != 400 {
			t.Fatalf("%s: %d %s, want 400", body, code, raw)
		}
	}
	if len(v.asked) != asked {
		t.Fatalf("Vertex AI was asked %v", v.asked[asked:])
	}
	// a rerank is not an embedding: it goes where it went before, never
	// to :embedContent
	postRetrieval(t, s, "/v1/rerank", `{"model":"google-vertex/gemini-embedding-2","query":"q","documents":["a"]}`)
	for _, a := range v.asked[asked:] {
		if strings.HasSuffix(a.path, ":embedContent") {
			t.Fatalf("a rerank was asked at %s", a.path)
		}
	}

	// the reporter's express mode: a key and no project, on the global
	// endpoint, the key in x-goog-api-key
	if err := provider.Save(provider.Provider{ID: "google-vertex", Name: "Google Vertex AI", Preset: provider.VertexPreset, Key: "AQ.Ab8RN6-gw"}); err != nil {
		t.Fatal(err)
	}
	s = New()
	if code, raw := post(`{"model":"google-vertex/gemini-embedding-2","input":"hello","dimensions":1024}`); code != 200 {
		t.Fatalf("express: %d %s", code, raw)
	}
	a := v.last(t)
	if a.path != "/v1/publishers/google/models/gemini-embedding-2:embedContent" || a.key != "AQ.Ab8RN6-gw" || a.auth != "" || strings.Contains(a.query, "AQ.") {
		t.Fatalf("express was asked %+v", a)
	}
}
