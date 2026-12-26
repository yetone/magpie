package provider

import (
	"slices"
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
// its own, which the caller asks (listsItself). The nearest comes first:
// models/x:latest is x:latest where a list has it beside x.
func (p *Provider) otherSpellings(model string) []string {
	base := bareSpelling(model)
	if p.IsVertex() {
		if b, ok := cutPrefixFold(base, "google/"); ok {
			base = bareSpelling(b)
		}
	}
	if base == "" {
		return nil
	}
	out := make([]string, 0, 5)
	add := func(id string) {
		if id != model && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	add(untrimmedTag(model))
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

// untrimmedTag is model with no slash at its ends and no models/ before it,
// and its :latest, if it has one, left on.
func untrimmedTag(model string) string {
	for {
		b := strings.TrimSpace(strings.Trim(strings.TrimSpace(model), "/"))
		b, _ = cutPrefixFold(b, geminiAPIPrefix)
		if b == model {
			return b
		}
		model = b
	}
}

// bareSpelling is model with no slash at its ends, no models/ before it
// and no :latest after it, however often and in whatever case they are
// written.
func bareSpelling(model string) string {
	for {
		b := untrimmedTag(model)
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
func (p *Provider) spellings(model string) []string {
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
func (p *Provider) listsItself(model string) bool { return listedAs(p.Available(), model) != "" }

// spelledFor is the id p lists the model by that a request names as model,
// where model is another spelling of it (otherSpellings); model itself for
// one p lists, and for one none of whose spellings it does.
func (p *Provider) spelledFor(model string) string {
	all := p.Available()
	if listedAs(all, model) != "" {
		return model
	}
	for _, id := range append(p.otherSpellings(model), p.unrouted(model)) {
		if l := listedAs(all, p.listedFor(id)); l != "" {
			return l
		}
	}
	return model
}

// askedFor is the id p lists the model by that a request names as model in
// another of its spellings (otherSpellings) or another case, model itself
// for any other. A request goes on by it: a price, a proxy, headers and
// what else the user set for the model are kept by the id they see, and
// were missed by one that asked for gemini/models/x or ollama/x:latest.
// Not rewritten: the vendor's own id of a model listed by another, an id at
// a thinking level, one a plugin listed a model by before (its fetch is to
// see that very id) and OpenRouter's variants (unrouted), which say more
// than the model does.
func (p *Provider) askedFor(model string) string {
	all := p.keptAvailable()
	has := func(id string) string {
		if l := listedAs(all, id); l != "" {
			return l
		}
		if slices.Contains(p.Models, id) {
			return id // typed by hand: no list has it
		}
		return ""
	}
	if l := has(model); l != "" {
		return l
	}
	for _, id := range p.otherSpellings(model) {
		if l := has(p.givenID(id)); l != "" {
			return l
		}
	}
	return model
}

// routingVariants are the suffixes OpenRouter takes after any model's id to
// say which of its hosts to try first (openrouter.ai/docs, Model Variants):
// x:nitro is x, and no list has it. Its other ones (:free, :batch,
// :thinking, :extended) are models of their own, listed as such.
var routingVariants = []string{"nitro", "floor", "exacto", "online"}

// unrouted is the model a request names with OpenRouter's routing variants
// after it, "" for an id that has none, for one p lists itself, and at any
// other provider.
func (p *Provider) unrouted(model string) string {
	if !strings.Contains(model, ":") || p.VendorPreset() != "openrouter" && !p.PicksUpstream() {
		return ""
	}
	id := bareSpelling(model)
	name := strings.LastIndexByte(id, '/') + 1
	parts := strings.Split(id[name:], ":")
	kept := slices.DeleteFunc(slices.Clone(parts[1:]), func(v string) bool {
		return slices.ContainsFunc(routingVariants, func(r string) bool { return strings.EqualFold(r, strings.TrimSpace(v)) })
	})
	if parts[0] == "" || len(kept) == len(parts)-1 || p.listsItself(model) {
		return ""
	}
	return id[:name] + strings.Join(append(parts[:1:1], kept...), ":")
}

// CountedNames are the ids a provider's model goes by, each written
// "<provider>/<model>", for a limit of some models to be asked of
// (access.Counts).
type CountedNames struct {
	// IDs are its ids as magpie lists it, as the vendor does, and as the
	// request wrote it
	IDs []string
	// Spelled are more ways to write a model p lists, which p doesn't list
	// itself: only a pattern that is an id, typed in full, means the model
	// by one. "*latest*" is no word on foo, though Ollama reads foo:latest
	// as it.
	Spelled []string
}

// CountedAs is what provider pid's model counts as: model as it is written
// when there is no such provider now.
func CountedAs(pid, model string) CountedNames {
	all := sharedAll()
	if i := slices.IndexFunc(all, func(p Provider) bool { return p.ID == pid }); i >= 0 {
		return all[i].CountedAs(model)
	}
	return CountedNames{IDs: []string{pid + "/" + model}}
}

// CountedAs are the ids p's model goes by, named as a request or the usage
// log does: the one p lists it by, a family's for its id at a level
// (listedFor), the vendor's own, every spelling the vendor takes for it
// (otherSpellings), and the model an OpenRouter variant is of (unrouted).
// A limit was asked of the id as written alone, and any other way to write
// it was neither counted nor refused.
func (p *Provider) CountedAs(model string) CountedNames {
	var n CountedNames
	add := func(to *[]string, id string) {
		if id = p.ID + "/" + id; !slices.Contains(n.IDs, id) && !slices.Contains(n.Spelled, id) {
			*to = append(*to, id)
		}
	}
	all, listed := p.keptAvailable(), false
	same := func(model string) {
		for _, id := range []string{model, p.OwnModelID(model), p.ListedModelID(model), p.listedFor(model)} {
			add(&n.IDs, id)
			listed = listed || listedAs(all, id) != ""
		}
	}
	same(model)
	same(p.askedFor(model)) // the one listed that this is a spelling of
	itself := listed
	for _, id := range p.otherSpellings(model) {
		if !itself {
			same(id)
		} else if listedAs(all, id) == "" {
			add(&n.Spelled, id)
		}
	}
	if id := p.unrouted(model); id != "" {
		same(id)
		same(p.askedFor(id))
	}
	return n
}
