package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// dashScopeAt is an embeddings request for one of DashScope's multimodal
// embedding models (provider.Provider.DashScopeEmbeds), which its
// OpenAI-compatible API doesn't serve: the inputs go to its own API as
// contents and the vectors come back as OpenAI's list. msg is why the
// request can't be sent there.
//
// An input is a string, or, as DashScope's own contents are written, an
// object of text, image, video or multi_images: OpenAI's API has no shape
// for a picture to embed.
func (j *jsonRetrieval) dashScopeAt(p provider.Provider, model string) (*vendorAsk, string) {
	contents, msg := dashScopeContents(j.req["input"])
	if msg != "" {
		return nil, msg
	}
	// it makes one vector of everything it is given, so several inputs
	// would come back as one
	if len(contents) > 1 && strings.HasPrefix(strings.ToLower(model), "qwen2.5-vl-embedding") {
		return nil, model + " makes one vector of all it is given: send one input a request"
	}
	dimensions, b64, msg := j.embeddingAs()
	if msg != "" {
		return nil, msg
	}
	body := map[string]any{"model": model, "input": map[string]any{"contents": contents}}
	if dimensions > 0 {
		body["parameters"] = map[string]any{"dimension": dimensions}
	}
	out, err := json.Marshal(body)
	if err != nil {
		return nil, err.Error()
	}
	return &vendorAsk{
		url:   p.DashScopeRoot() + provider.DashScopeEmbedPath,
		body:  out,
		proto: provider.Chat,
		answer: func(_ context.Context, b []byte) ([]byte, string, int, int, error) {
			return dashScopeEmbedding(b, model, b64, len(contents))
		},
	}, ""
}

// dashScopeContents is an embeddings input as DashScope's contents.
func dashScopeContents(raw json.RawMessage) ([]map[string]any, string) {
	const want = "\"input\" is a string, or a list of strings or of {\"text\"}, {\"image\"}, {\"video\"} objects"
	var many []json.RawMessage
	if json.Unmarshal(raw, &many) != nil {
		many = []json.RawMessage{raw}
	}
	var out []map[string]any
	for _, one := range many {
		var text string
		if json.Unmarshal(one, &text) == nil && string(one) != "null" {
			if text == "" {
				return nil, "\"input\" is empty: there is nothing to embed"
			}
			out = append(out, map[string]any{"text": text})
			continue
		}
		var obj map[string]any
		if json.Unmarshal(one, &obj) != nil || len(obj) == 0 {
			return nil, want
		}
		for k := range obj {
			switch k {
			case "text", "image", "video", "multi_images":
			default:
				return nil, want
			}
		}
		out = append(out, obj)
	}
	if len(out) == 0 {
		return nil, "\"input\" is empty: there is nothing to embed"
	}
	return out, ""
}

// dashScopeEmbedding is DashScope's answer as OpenAI's list, in the order
// of the inputs. asked is how many there were: a vector short of that
// would be taken for another input's.
//
// Its tokens are counted by model: total_tokens with output_tokens in it,
// or the text's input_tokens and the pictures' image_tokens apart, unless
// input_tokens_details says input_tokens is both.
func dashScopeEmbedding(b []byte, model string, b64 bool, asked int) ([]byte, string, int, int, error) {
	var res struct {
		Output struct {
			Embeddings []struct {
				Index     int       `json:"index"`
				Embedding []float64 `json:"embedding"`
			} `json:"embeddings"`
		} `json:"output"`
		Usage struct {
			Input   int             `json:"input_tokens"`
			Image   int             `json:"image_tokens"`
			Output  int             `json:"output_tokens"`
			Total   int             `json:"total_tokens"`
			Details json.RawMessage `json:"input_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, "", 0, 0, fmt.Errorf("the answer isn't DashScope's multimodal embedding: %v", err)
	}
	if len(res.Output.Embeddings) == 0 {
		if said := dashScopeSaid(b); said != "" {
			return nil, "", 0, 0, errors.New(said)
		}
		return nil, "", 0, 0, errors.New("DashScope's multimodal embedding answer has no embedding")
	}
	vectors := make([][]float64, asked)
	for _, e := range res.Output.Embeddings {
		if e.Index < 0 || e.Index >= asked || vectors[e.Index] != nil || len(e.Embedding) == 0 {
			return nil, "", 0, 0, fmt.Errorf("DashScope answered %d embeddings for %d inputs", len(res.Output.Embeddings), asked)
		}
		vectors[e.Index] = e.Embedding
	}
	for _, v := range vectors {
		if v == nil {
			return nil, "", 0, 0, fmt.Errorf("DashScope answered %d embeddings for %d inputs", len(res.Output.Embeddings), asked)
		}
	}
	u := res.Usage
	tokens := u.Input
	switch {
	case u.Total > 0:
		tokens = u.Total - u.Output
	case len(u.Details) == 0 || string(u.Details) == "null":
		tokens += u.Image
	}
	out, err := embeddingList(model, vectors, b64, tokens)
	return out, "application/json", tokens, 0, err
}
