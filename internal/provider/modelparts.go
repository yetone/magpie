package provider

// A model's name split at its provider (bestforestdz on X): a gateway that
// lists its models as "<provider>/<model>" but asks its Gemini API for one
// at /models/<model>, with the provider in a header of its own
// (X-Model-Provider-Id); asked at /models/<provider>/<model> it answers
// 401.
//
//   - ${modelProvider} in a value of the provider's Headers, or of a
//     model's own (ModelHeaders), is the part of the name the model is
//     asked by upstream — its upstream name, else its id — before its
//     first "/"; ${modelName} is the part after it. A name with no "/"
//     has no provider: ${modelProvider} is "" and ${modelName} the whole
//     name. A header these leave empty (no provider, or a request for no
//     model: a list, a balance) isn't sent; a literal placeholder never
//     is.
//   - A provider whose headers carry ${modelProvider} for a model asks
//     the Gemini API for it by ${modelName}, at /models/<model>: the
//     header says the provider, so the URL names the model alone
//     (GeminiURLModel). Without it the URL keeps the whole name, slashes
//     and all, which the relays of #6695 route by (GeminiModelPath).
//   - Only a Gemini URL changes: on every other API, and on Vertex AI's
//     and Factory's Gemini routes, the model goes out as it did. The
//     headers are a key's provider's alone, as Headers are, so a signed-in
//     account or a plugin is asked as before.

import (
	"context"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// ModelProviderPlaceholder is what a header writes for the provider part
// of the model's name; ModelNamePlaceholder for the rest of it.
const (
	ModelProviderPlaceholder = "${modelProvider}"
	ModelNamePlaceholder     = "${modelName}"
)

// ModelParts is name's provider and model: split at its first "/", after
// the models/ Google's own lists name a model by. A name with no "/", or
// with nothing on one side of it, has no provider.
func ModelParts(name string) (prov, model string) {
	name = strings.TrimPrefix(name, "models/")
	if p, m, ok := strings.Cut(name, "/"); ok && p != "" && m != "" {
		return p, m
	}
	return "", name
}

// namesModel says s names a part of the model's name.
func namesModel(s string) bool {
	return strings.Contains(s, ModelProviderPlaceholder) || strings.Contains(s, ModelNamePlaceholder)
}

// SplitsModel says the headers p sends for model carry the provider part
// of its name (${modelProvider}), its own or the model's.
func (p Provider) SplitsModel(model string) bool {
	if p.Account != nil { // a signed-in account or a plugin
		return false
	}
	for _, v := range p.headersFor(model) {
		if strings.Contains(v, ModelProviderPlaceholder) {
			return true
		}
	}
	return false
}

// GeminiURLModel is the name p's Gemini URL asks model by when it goes
// out as sent: the part after its provider when p's headers carry that
// (SplitsModel), else sent itself.
func (p Provider) GeminiURLModel(model, sent string) string {
	if prov, rest := ModelParts(sent); prov != "" && p.SplitsModel(model) {
		return rest
	}
	return sent
}

type sentCtxKey struct{}

type ctxSent struct{ pid, name string }

// WithSentName is ctx carrying the name provider pid's requests ask the
// model by upstream (its upstream name, its effort's id), which
// ${modelProvider} and ${modelName} in its headers are the parts of.
func WithSentName(ctx context.Context, pid, name string) context.Context {
	if pid == "" || name == "" {
		return ctx
	}
	return context.WithValue(ctx, sentCtxKey{}, ctxSent{pid, name})
}

// sentOf is the name p's requests of ctx ask their model by upstream: the
// one the gateway gave (WithSentName), else the upstream name of the
// model ctx says is asked (WithModel), "" for none.
func (p Provider) sentOf(ctx context.Context, model string) string {
	if ctx != nil {
		if s, ok := ctx.Value(sentCtxKey{}).(ctxSent); ok && s.pid == p.ID {
			return s.name
		}
	}
	if model == "" {
		return ""
	}
	return UpstreamNameIn(settings.Shared().Wires(), p.ID, model)
}
