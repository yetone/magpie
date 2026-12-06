package gateway

import (
	"slices"

	"github.com/yetone/magpie/internal/provider"
)

// AskProtocol is the API magpie's own ask of model ("<provider>/<model>")
// is put to the gateway in: memory's reading of conversations and its
// tidy, and the translation of the Plugins page's and Library's listings
// (internal/gui completeAs). It is the API the provider is asked the
// model on first (usable, and Claude on Messages where it is served, as
// attempt asks it), of Chat, Responses and Anthropic, so the ask is
// relayed as written, as an agent speaking that API is, and not
// translated from Anthropic's Messages: the translation adds what an
// agent's own request wouldn't carry (prompt_cache_key, ownCacheKey), and
// a vendor that turns that away answered every translation with 400
// while a client's own Chat request got 200 (Timzevk on X, Index-Translate
// on a provider added by its address). Anthropic for a routing group,
// whose members may speak different APIs, a model no provider has, or
// one served on Gemini alone, which is translated as before.
func (s *Server) AskProtocol(model string) provider.Protocol {
	if provider.IsGroupRef(model) {
		return provider.Anthropic
	}
	p, m, ok := provider.Resolve(model)
	if !ok {
		return provider.Anthropic
	}
	apis := s.usable(p, m)
	if p.OnMessages(m) && slices.Contains(apis, provider.Anthropic) {
		return provider.Anthropic
	}
	for _, proto := range apis {
		switch proto {
		case provider.Chat, provider.Responses, provider.Anthropic:
			return proto
		}
	}
	return provider.Anthropic
}
