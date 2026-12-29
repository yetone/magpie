package gateway

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// openAIImageOwn are the fields of OpenAI's images API magpie doesn't read
// itself, beside those of an edit alone (openAIEditOwn): sent on as they
// came, since a GIF's frame_count was lost on the way (#5329, #11249).
// Never stream or partial_images: the answer is read whole.
var openAIImageOwn = []string{"moderation", "output_compression", "safety_identifier", "svg", "frame_count", "frame_duration_ms"}

// openAIEditOwn are those only an edit takes.
var openAIEditOwn = []string{"encrypted_edit_state", "previous_request_id", "store"}

// openRouterOwn are the fields OpenRouter's Image API documents that
// magpie neither reads nor builds itself.
var openRouterOwn = []string{"aspect_ratio", "seed", "output_compression", "frame_count", "frame_duration_ms", "image_edit_details", "provider"}

// ownFields are the caller's fields magpie doesn't read, as p's
// OpenAI-compatible images API is sent them for model (its name at the
// vendor): beside magpie's own, which stand over them. A vendor's own
// (negative_prompt, seed, watermark) can only be asked for that way.
//
// A model of OpenAI's, there or at a relay, is sent only what OpenAI
// documents for it: it refuses a request over a field it doesn't know,
// and a client's stray one was left out before. Another magpie judges
// for itself and is sent them all. A ChatGPT account and Copilot, which
// take a set of fields of their own, are sent none.
func (d drawing) ownFields(p provider.Provider, model string) map[string]any {
	if drawsCodex(p) || drawsCopilot(p) {
		return nil
	}
	return d.fieldsWhere(func(k string) bool {
		if p.IsRemoteMagpie() {
			return true
		}
		m := strings.ToLower(model)
		switch {
		case strings.Contains(m, "dall-e"):
			return k == "style"
		case gptImageAny(model), fixedSizes(model), p.OpenAIs(), p.IsAzure():
			// (an Azure deployment has a name of the user's own.)
			// input_fidelity is GPT Image 1's: OpenAI says to leave it out
			// for GPT Image 2 and later
			return slices.Contains(openAIImageOwn, k) || len(d.Images) > 0 &&
				(slices.Contains(openAIEditOwn, k) || k == "input_fidelity" && fixedSizes(model))
		}
		return true
	})
}

// fieldsWhere are d's Extra fields keep names, a form's text read as the
// JSON it is; never one that would have the answer streamed.
func (d drawing) fieldsWhere(keep func(k string) bool) map[string]any {
	out := map[string]any{}
	for k, v := range d.Extra {
		if k == "stream" || k == "partial_images" || !keep(k) {
			continue
		}
		if d.Form {
			v = formValue(k, v, nil)
		}
		out[k] = v
	}
	return out
}

// formText is v as a multipart form's field holds it: text as it is, any
// other value as its JSON.
func formText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
