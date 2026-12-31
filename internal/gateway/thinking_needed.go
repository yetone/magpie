package gateway

import (
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// thinkingNeededRefusal is an upstream turning away a Messages request
// whose thinking isn't "enabled": thinking left out, or turned off as
// magpie does for a vendor's model asked without it
// (thinkingOffUnlessAsked). A relay in front of such a model answered
// Claude Desktop's connection check ({"max_tokens":1,"messages":[…"."]},
// no thinking) with `thinking.type must be "enabled"` (cybercaius on
// Discord, v0.1.1862, his own 天翼云 provider). Read off the reply, not
// the provider: any upstream that says it is asked again thinking.
var thinkingNeededRefusal = lazyre.New(`(?i)thinking[._ ]type\W+(?:must|should|has to) be\W+enabled\b`)

// thinkingNeeded is how unfit remembers an upstream that takes model only
// with thinking enabled (thinkingNeededRefusal).
func thinkingNeeded(model string) string { return "thinking needed\x00" + model }

// neededBudget is the thinking budget a request that asked for none is
// sent at, for a model that needs thinking: Anthropic's least, which the
// reply limit is raised past (withThinkingEnabled).
const neededBudget = 1024

// withThinkingEnabled is a Messages body that asked for no thinking, or
// turned it off, sent thinking at the least budget instead, for a model
// that takes no other: max_tokens is raised past the budget by what was
// asked (a budget must be below it), and the sampling a thinking request
// is refused with (temperature, top_p, top_k) left out. false for a body
// that asks to think already, or isn't JSON.
func withThinkingEnabled(body []byte) ([]byte, bool) {
	if !jsonread.ValidBytes(body) {
		return nil, false
	}
	switch topGet(body, "thinking").Get("type").String() {
	case "enabled", "adaptive":
		return nil, false
	}
	maxTokens := topGet(body, "max_tokens").Int()
	if maxTokens <= neededBudget {
		maxTokens = neededBudget + max(maxTokens, 1)
	}
	out := withoutFields(body, "temperature", "top_p", "top_k")
	out = withFields(out, map[string]any{
		"thinking":   map[string]any{"type": "enabled", "budget_tokens": neededBudget},
		"max_tokens": maxTokens,
	})
	return out, true
}

// markThinkingNeeded remembers that p takes model only thinking, by the
// name magpie knows it and the vendor's (wire), which forwardOnce reads
// off the body: thinking enabled isn't made adaptive for it there, as
// "enabled" is the one type it said it takes.
func (s *Server) markThinkingNeeded(p provider.Provider, to provider.Protocol, model, wire string) {
	s.markUnfit(p.ID, thinkingNeeded(model), to)
	if wire != "" && wire != model {
		s.markUnfit(p.ID, thinkingNeeded(wire), to)
	}
}

// adaptiveNeededRefusal is an upstream turning thinking "enabled" away for
// a model that thinks adaptively alone: Anthropic's own `"thinking.type.
// enabled" is not supported for this model. Use "thinking.type.adaptive"
// and "output_config.effort"…`, and a relay's `claude-opus-5-5 requires
// adaptive thinking; omit thinking or use thinking.type=adaptive and
// output_config.effort` (elonnzhang on Discord, his own xxAPI provider).
// Its thinking "enabled" was magpie's: a model by a name adaptiveOnly
// doesn't know, or one its upstream said takes thinking "enabled" alone
// (thinkingNeededRefusal), which a relay in front of several channels can
// say of one model in both ways.
var adaptiveNeededRefusal = lazyre.New(`(?i)thinking\.type\.enabled\W+is not supported|requires adaptive thinking\W+omit thinking|use\W+thinking\.type\W?[=.:]\W?adaptive\b`)

// adaptiveNeeded is how unfit remembers an upstream that takes model's
// thinking adaptively alone (adaptiveNeededRefusal), over what
// thinkingNeeded remembers of it.
func adaptiveNeeded(model string) string { return "adaptive needed\x00" + model }

// thinkingAsTaken is a Messages body's thinking as forwardOnce sends it to
// p: "enabled" made adaptive for a model that thinks adaptively alone
// (adaptiveThinking), unless its upstream said it takes "enabled" alone
// (thinkingNeeded); whatever its name, for one its upstream turned
// "enabled" away for (adaptiveNeeded), which is the later word.
func (s *Server) thinkingAsTaken(p provider.Provider, body []byte) []byte {
	m := modelOf(body)
	switch {
	case m != "" && !s.fits(p.ID, adaptiveNeeded(m), provider.Anthropic):
		return asAdaptive(body)
	case m == "" || s.fits(p.ID, thinkingNeeded(m), provider.Anthropic):
		return adaptiveThinking(body)
	}
	return body
}

// refuseEnabledThinking learns, from a Messages 400, that p's upstream
// takes body's model thinking adaptively alone: body sent thinking
// "enabled" (thinkingAsTaken) and the refusal says to send it adaptive.
// true when that is new, so the request is made again, adaptive.
func (s *Server) refuseEnabledThinking(p provider.Provider, errBody, body []byte) bool {
	m := modelOf(body)
	if m == "" || !adaptiveNeededRefusal.Match(errBody) || !s.fits(p.ID, adaptiveNeeded(m), provider.Anthropic) {
		return false
	}
	if topGet(s.thinkingAsTaken(p, body), "thinking").Get("type").String() != "enabled" {
		return false
	}
	s.markUnfit(p.ID, adaptiveNeeded(m), provider.Anthropic)
	return true
}
