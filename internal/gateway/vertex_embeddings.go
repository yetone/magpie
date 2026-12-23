package gateway

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// nativeAt asks Vertex AI's Gemini embedding models (gemini-embedding-001,
// gemini-embedding-2…) on their own :embedContent, since Vertex AI has no
// OpenAI-style /embeddings for them (#8799, chrisjian). The shape is
// Google's own SDK's (python-genai's EMBED_CONTENT for a Vertex AI model
// named gemini): {"content":{"parts":[{"text"}]}}, dimensions as
// embedContentConfig.outputDimensionality, and the answer's
// embedding.values with usageMetadata.promptTokenCount. One text a
// request: a list of more is turned away, as is a token list. nil for
// every other provider, model and retrieval (rerank, decisions), which
// are asked as before, but for DashScope's multimodal embedding models,
// asked in DashScope's own shape (dashscopeEmbed).
func (j *jsonRetrieval) nativeAt(p provider.Provider, model string) (*vendorAsk, string) {
	if j.embeds && p.DashScopeEmbeds(model) {
		return j.dashScopeAt(p, model)
	}
	if !j.embeds || !p.IsVertex() || p.IsPlugin() || p.IsRemoteMagpie() || p.Account != nil {
		return nil, ""
	}
	bare := strings.TrimPrefix(strings.TrimPrefix(model, "google/"), "models/")
	if !strings.HasPrefix(strings.ToLower(bare), "gemini-embedding") {
		return nil, ""
	}
	var input string
	if err := json.Unmarshal(j.req["input"], &input); err != nil {
		var list []string
		if json.Unmarshal(j.req["input"], &list) != nil || len(list) != 1 {
			return nil, "Vertex AI's " + bare + " embeds one text a request: send \"input\" as one string"
		}
		input = list[0]
	}
	if strings.TrimSpace(input) == "" {
		return nil, "\"input\" is empty: there is nothing to embed"
	}
	body := map[string]any{"content": map[string]any{"parts": []map[string]string{{"text": input}}}}
	dimensions, b64, msg := j.embeddingAs()
	if msg != "" {
		return nil, msg
	}
	if dimensions > 0 {
		body["embedContentConfig"] = map[string]any{"outputDimensionality": dimensions}
	}
	out, err := json.Marshal(body)
	if err != nil {
		return nil, err.Error()
	}
	return &vendorAsk{
		url:   strings.TrimRight(p.Base(provider.Gemini), "/") + "/publishers/google/models/" + provider.GeminiModelPath(bare) + ":embedContent",
		body:  out,
		proto: provider.Gemini,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			return vertexEmbedding(b, model, b64)
		},
	}, ""
}

// vertexEmbedding is Vertex AI's :embedContent answer as OpenAI's
// embeddings list, with the tokens it counted; base64 is the values as
// OpenAI gives them so, little-endian float32s.
func vertexEmbedding(b []byte, model string, b64 bool) ([]byte, string, int, int, error) {
	var res struct {
		Embedding struct {
			Values []float64 `json:"values"`
		} `json:"embedding"`
		Usage struct {
			Prompt int `json:"promptTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, "", 0, 0, fmt.Errorf("the answer isn't Vertex AI's embedContent: %v", err)
	}
	if len(res.Embedding.Values) == 0 {
		return nil, "", 0, 0, errors.New("Vertex AI's embedContent answer has no embedding")
	}
	out, err := embeddingList(model, [][]float64{res.Embedding.Values}, b64, res.Usage.Prompt)
	return out, "application/json", res.Usage.Prompt, 0, err
}

// embeddingList is vectors as OpenAI's embeddings list, with the tokens the
// vendor counted; base64 is each vector as OpenAI gives it so,
// little-endian float32s.
func embeddingList(model string, vectors [][]float64, b64 bool, tokens int) ([]byte, error) {
	data := make([]map[string]any, len(vectors))
	for i, vec := range vectors {
		var emb any = vec
		if b64 {
			buf := make([]byte, 4*len(vec))
			for j, v := range vec {
				binary.LittleEndian.PutUint32(buf[4*j:], math.Float32bits(float32(v)))
			}
			emb = base64.StdEncoding.EncodeToString(buf)
		}
		data[i] = map[string]any{"object": "embedding", "index": i, "embedding": emb}
	}
	return json.Marshal(map[string]any{
		"object": "list",
		"data":   data,
		"model":  model,
		"usage":  map[string]int{"prompt_tokens": tokens, "total_tokens": tokens},
	})
}

// embeddingAs reads the two of OpenAI's embedding settings a vendor's own
// API is given in another shape: dimensions (0 when unset) and whether the
// answer is asked as base64. msg is why the request can't be sent.
func (j *jsonRetrieval) embeddingAs() (dimensions int, b64 bool, msg string) {
	if raw := j.req["dimensions"]; len(raw) > 0 && string(raw) != "null" {
		if json.Unmarshal(raw, &dimensions) != nil || dimensions <= 0 {
			return 0, false, "\"dimensions\" is a positive whole number"
		}
	}
	var format string
	json.Unmarshal(j.req["encoding_format"], &format)
	switch format {
	case "", "float", "base64":
	default:
		return 0, false, fmt.Sprintf("encoding_format %q isn't float or base64", format)
	}
	return dimensions, format == "base64", ""
}
