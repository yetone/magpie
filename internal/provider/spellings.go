package provider

import (
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// ollamaLatest is the tag Ollama reads a name with none as having: llama3
// and llama3:latest are one model.
const ollamaLatest = ":latest"

// otherSpellings are the ids a vendor takes for the very model p is asked
// for as model: without the slashes a server cleans away (goog//x), with
// and without the models/ Google's API lists every model under
// (GeminiModelPath drops it), with and without Ollama's :latest, and at
// Vertex AI with and without the google/ its OpenAI-compatible API names a
// Gemini by. A request may write any of them, and what the user said of
// the model they said of the one they see. One p lists itself is a model of
// its own, which the caller asks (listsItself).
func (p Provider) otherSpellings(model string) []string {
	base := bareSpelling(model)
	if p.IsVertex() {
		if b, ok := cutPrefixFold(base, "google/"); ok {
			base = bareSpelling(b)
		}
	}
	if base == "" {
		return nil
	}
	out := make([]string, 0, 4)
	add := func(id string) {
		if id != model {
			out = append(out, id)
		}
	}
	add(base)
	add(geminiAPIPrefix + base)
	if !strings.Contains(base[strings.LastIndexByte(base, '/')+1:], ":") {
		add(base + ollamaLatest) // a name with a tag has that one
	}
	if p.IsVertex() {
		add("google/" + base)
	}
	return out
}

// bareSpelling is model with no slash at its ends, no models/ before it
// and no :latest after it, however often and in whatever case they are
// written.
func bareSpelling(model string) string {
	for {
		b := strings.TrimSpace(strings.Trim(strings.TrimSpace(model), "/"))
		b, _ = cutPrefixFold(b, geminiAPIPrefix)
		if n := len(b) - len(ollamaLatest); n >= 0 && strings.EqualFold(b[n:], ollamaLatest) {
			b = b[:n]
		}
		if b == model {
			return b
		}
		model = b
	}
}

// cutPrefixFold is strings.CutPrefix, the prefix in any case.
func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return s[len(prefix):], true
}

// spellings is model and its otherSpellings.
func (p Provider) spellings(model string) []string {
	return append([]string{model}, p.otherSpellings(model)...)
}

// listedAs is the id that list, a provider's models, has the first of ids
// it has by, each as it is written, or else in another case; "" when it has
// none.
func listedAs(list []catalog.Model, ids ...string) string {
	for _, id := range ids {
		fold := ""
		for _, m := range list {
			if m.ID == id {
				return id
			}
			if fold == "" && strings.EqualFold(m.ID, id) {
				fold = m.ID
			}
		}
		if fold != "" {
			return fold
		}
	}
	return ""
}

// listsItself is whether p lists a model by the id model, in any case.
func (p Provider) listsItself(model string) bool { return listedAs(p.Available(), model) != "" }

// spelledFor is the id p lists the model by that a request names as model,
// where model is another spelling of it (otherSpellings); model itself for
// one p lists, and for one none of whose spellings it does.
func (p Provider) spelledFor(model string) string {
	all := p.Available()
	if listedAs(all, model) != "" {
		return model
	}
	for _, id := range p.otherSpellings(model) {
		if l := listedAs(all, p.listedFor(id)); l != "" {
			return l
		}
	}
	return model
}
