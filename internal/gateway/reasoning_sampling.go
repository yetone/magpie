package gateway

import (
	"context"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// openAIReasoningSampling is body without temperature and top_p when it
// goes to a reasoning model of OpenAI's, on a server OpenAI's rules run,
// at a reasoning effort other than none. OpenAI's reasoning models (o1 and
// later, GPT-5 and later) take sampling only with reasoning off, at effort
// none, and answer anything else with a 400 that fails the whole request:
// "Unsupported value: 'temperature' does not support 0.1 with this model.
// Only the default (1) value is supported." (#7867, an OpenAI key in a
// routing group, gpt-6-luna and gpt-6.1-terra at reasoning_effort medium),
// or on Copilot "Unsupported parameter: 'temperature' is not supported
// with this model." (#6388, gpt-6-luna from a Messages client).
//
// Fitted on the body as it goes out (forwardOnce), after the user's own
// fields, so every route to it is alike: relayed on Chat or Responses,
// translated from another API, and a routing group's member, whose
// request the group builds before it knows which member serves it.
//
// The servers are OpenAI's own API with a key, Azure OpenAI and a Copilot
// account; the ChatGPT backend's account drops sampling already
// (codex_request.go). A relay, OpenRouter or a plugin keeps what the
// client sent: their rules are theirs, and a refusal there is read as it
// comes (refusedSampling). Effort none keeps it, as OpenAI takes it then.
// No effort at all keeps it for a model that has a none level, whose
// default OpenAI doesn't say (GPT-5.1's is none), and the refusal, if
// one comes, is asked again without and remembered for turns at the
// model's default (samplingClass); a model with no none level always
// reasons, and goes without.
//
// own: magpie's own request set the sampling itself (OwnSampling), as
// the routing classifier's temperature 0, and nobody else asked for it.
// It goes without on any server, a relay's and a plugin's too, unless
// its effort is none on a model known to take none: a relay passes it to
// OpenAI, whose 400 a first try was spent on, and at its default a model
// may reason (zyh6036 on X: 路由分类器 on GPT-6.2 Sol, refused).
func openAIReasoningSampling(p provider.Provider, to provider.Protocol, body []byte, own bool) []byte {
	if to != provider.Chat && to != provider.Responses {
		return body
	}
	if !topGet(body, "temperature").Exists() && !topGet(body, "top_p").Exists() {
		return body
	}
	if !own && !openAIRules(p, to) {
		return body
	}
	model := modelOf(body)
	if !openAIReasoningModel(model) {
		return body
	}
	takesNone := slices.Contains(p.Known(model), "none")
	switch e := bodyEffort(to, body); {
	case strings.EqualFold(e, "none") && (takesNone || !own):
		return body
	case e == "" && takesNone && !own:
		return body
	}
	return withoutFields(body, "temperature", "top_p")
}

// ownSamplingKey marks a request whose sampling magpie set (OwnSampling).
type ownSamplingKey struct{}

// OwnSampling is ctx for a request magpie makes of its own with
// temperature or top_p it chose, nobody else: the routing classifier's
// and the effort ask's temperature 0, a side call's cooler try
// (internal/gui's completeAs). Such sampling is left out for an OpenAI
// reasoning model wherever it goes (openAIReasoningSampling's own).
func OwnSampling(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownSamplingKey{}, true)
}

// ownSampling tells whether ctx's request carries sampling magpie set
// (OwnSampling).
func ownSampling(ctx context.Context) bool {
	own, _ := ctx.Value(ownSamplingKey{}).(bool)
	return own
}

// cutAskedLowerKey marks a request whose caller asks it again itself with
// less reasoning when its reply is cut (CutAskedLower).
type cutAskedLowerKey struct{}

// CutAskedLower is ctx for a request of magpie's own that is asked again
// with thinking off when its reply is cut at its length having said nothing
// (internal/gui's completeAs, at a level the user picked). Nobody else is
// asked it at that level first: the same model at a provider's other key and
// at a group's next, paid, member each spent the whole reply limit on
// reasoning too, and then the next ask, with none, answered in seconds
// (JJasonSun, #11807).
func CutAskedLower(ctx context.Context) context.Context {
	return context.WithValue(ctx, cutAskedLowerKey{}, true)
}

// cutAskedLower tells whether ctx's caller asks a cut reply's request
// again itself (CutAskedLower).
func cutAskedLower(ctx context.Context) bool {
	own, _ := ctx.Value(cutAskedLowerKey{}).(bool)
	return own
}

// openAIRules is whether p's server is one whose sampling rules are
// OpenAI's: its API with a key (not a relay), Azure OpenAI, or a Copilot
// account, which serves OpenAI's models under their own names.
func openAIRules(p provider.Provider, to provider.Protocol) bool {
	if copilotAccount(p) {
		return true
	}
	if p.Account != nil {
		return false // a plugin, or another subscription
	}
	return p.IsAzure() || provider.OpenAIHost(provider.HostOf(p.Base(to)))
}

// openAIReasoningName is an OpenAI reasoning model's id: o1, o3, o4-mini
// and the like, and gpt-5 and later (gpt-5-mini, gpt-5.1, gpt-6-luna,
// gpt-6.1-terra, gpt-10…).
var openAIReasoningName = lazyre.New(`^(?:o[1-9]\d*(?:-|$)|gpt-(?:[5-9]|[1-9]\d+)(?:[.-]|$))`)

// openAIReasoningModel is whether model is one of OpenAI's reasoning
// models by its id. A chat variant (gpt-5-chat-latest) doesn't reason and
// keeps its sampling.
func openAIReasoningModel(model string) bool {
	m := strings.ToLower(model)
	return openAIReasoningName.MatchString(m) && !strings.Contains(m, "-chat")
}

// withReasoningSampling is refused, the sampling fields a refusal named,
// with the other ones body carries when it went to an OpenAI reasoning
// model where OpenAI's rules run: such a model takes neither temperature
// nor top_p while it reasons, and Copilot names one field a refusal, so a
// request carrying both was asked again with the other and turned away a
// second time, the client given the 400 (#6388).
func withReasoningSampling(p provider.Provider, to provider.Protocol, body []byte, refused []string) []string {
	if len(refused) == 0 || !openAIRules(p, to) || !openAIReasoningModel(modelOf(body)) {
		return refused
	}
	for _, f := range []string{"temperature", "top_p"} {
		if !slices.Contains(refused, f) && topGet(body, f).Exists() {
			refused = append(refused, f)
		}
	}
	return refused
}

// onlyDefaultSampling is a vendor taking a sampling field at its default
// value alone, in OpenAI's words: "Unsupported value: 'temperature' does
// not support 0.1 with this model. Only the default (1) value is
// supported." (#7867). Leaving the field out asks for that default, so
// this is the field's refusal, unlike a value out of a range the model
// takes ("'1.5' is not supported for 'temperature'", #9114), which goes
// back to the client as it came. The quotes may come escaped, in a
// relay's prose around the vendor's JSON.
var onlyDefaultSampling = lazyre.New(`(?i)\\?['"\x60](temperature|top_p|top_k|presence_penalty|frequency_penalty)\\?['"\x60]\s+does not support\b.{0,120}?\bonly the default\b`)

// fixedSampling is a server that fixes a sampling field naming the one
// value it takes: Moonshot's "invalid temperature: only 1 is allowed for
// this model" and Volcengine Ark's "`temperature` only 1 is allowed for
// this model" (#4495), which a relay in front of either passes on
// (heliar126 on X, Kimi K3.2 Flash). It is asked again at that value first
// (onlySampling), and without the field when that is refused too: left out,
// most servers fill the value in. A range or a list of values ("only 0 to 1
// is allowed") is a value's refusal, and goes back to the client as it came
// (#9114).
var fixedSampling = lazyre.New(`(?i)(?:^|[^\w.-])(temperature|top_?p|top_?k|presence_?penalty|frequency_?penalty)\\?['"\x60]?\s*:?\s+only (-?(?:0|[1-9]\d*)(?:\.\d+)?) is allowed\b`)

// fixedRefused lists the sampling fields body carries that msg says the
// model takes at one value alone: its default (onlyDefaultSampling), one
// it names (fixedSampling), or none at all, in Claude's words
// (samplingDeprecated). A Claude calling one of temperature, top_p and
// top_k deprecated takes none of the three (samplingRefused), so all are
// listed at once.
func fixedRefused(status int, msg, body []byte) []string {
	if !badRequest(status) {
		return nil
	}
	var out []string
	add := func(f string) {
		if !slices.Contains(out, f) && topGet(body, f).Exists() {
			out = append(out, f)
		}
	}
	for _, re := range []*lazyre.RE{onlyDefaultSampling, fixedSampling, samplingDeprecated} {
		for _, m := range re.FindAllSubmatch(msg, -1) {
			add(strings.ToLower(string(m[1])))
			if len(m) > 2 && strings.EqualFold(string(m[2]), "deprecated") {
				add("temperature")
				add("top_p")
				add("top_k")
			}
		}
	}
	return out
}

// withoutFixedSampling is a Messages body without temperature and top_p
// when the provider's own list says its model takes neither
// (RejectsTemperature), as a Chat or Responses one goes: MiniMax fixes
// both on its Anthropic endpoint, where its presets are asked. A Claude is
// left to samplingAsTaken, which knows which of them refuse sampling.
func withoutFixedSampling(p provider.Provider, model string, body []byte) []byte {
	if anthropicModel.MatchString(model) || !p.RejectsTemperature(model) {
		return body
	}
	return withoutFields(body, "temperature", "top_p")
}

// samplingClassOf is samplingClass of the turn body asks for. A Messages
// body may say it by its thinking alone, with no effort named: a refusal
// while the model thinks says nothing of a turn with thinking off.
func samplingClassOf(proto provider.Protocol, body []byte) string {
	e := bodyEffort(proto, body)
	if e == "" && proto == provider.Anthropic {
		switch topGet(body, "thinking").Get("type").String() {
		case "":
		case "disabled", "between_tools":
			e = "none"
		default:
			e = "on"
		}
	}
	return samplingClass(e)
}

// samplingClass is the reasoning a turn asked for, as a sampling field's
// refusal is remembered under it (samplingFieldRefused): "none" with
// reasoning off, "default" with no effort named, and "on" at any level.
// OpenAI's reasoning models take temperature at none alone, so a refusal
// at medium says nothing of a turn at none (#7867).
func samplingClass(effort string) string {
	switch e := strings.ToLower(strings.TrimSpace(effort)); e {
	case "none":
		return "none"
	case "":
		return "default"
	}
	return "on"
}
