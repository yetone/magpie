package provider

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// Codex's Persistent is GPT-6.3 Astra's way of working on one task for up
// to a day: Codex keeps "persistent" as the setting, gives the model its
// persistent-mode instructions and deadline itself (the entry's
// model_messages.persistent_turn_budget), and asks the Responses API for
// reasoning.effort "disabled", the API's word for it (codex-rs protocol
// openai_models/reasoning_effort.rs). Codex's own catalog
// (models-manager/models.json) lists it on gpt-6.3-astra alone, and Codex
// drops it on Bedrock and Vertex, which don't take "disabled"
// (model-provider capabilities.rs). A ChatGPT account's list says it
// already; OpenAI's own API is offered it here. Another vendor's
// gpt-6.3-astra (Copilot's, a relay's) isn't: whether it takes "disabled"
// is unknown, and the gateway sends max there (fitEffort).

// persistentFamily reports whether a bare id names a GPT Astra from 6.3 on,
// its dated snapshots included: not gpt-6.2-astra, nor a Sol or Terra.
func persistentFamily(bare string) bool {
	f := catalog.FamilyOf(bare)
	return f.Name == "gpt-astra" && slices.Compare(f.Version, []int{6, 3}) >= 0
}

// OffersPersistent reports whether Codex offers its Persistent on the
// model, by the id a vendor serves it under, as OffersUltra reads one.
func OffersPersistent(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if id == "" {
		return false
	}
	return catalog.IsOneLike(id, persistentFamily)
}

// TakesPersistent reports whether p is OpenAI's own API with a key, which
// takes reasoning.effort "disabled" as Codex sends it there. A ChatGPT
// account's models say whether they have it in their own list.
func (p Provider) TakesPersistent() bool {
	return p.Account == nil && !p.IsPlugin() && openAIHost(HostOf(p.Base(Responses)))
}

// withPersistent adds Codex's persistent to the levels of a model that
// offers it and reasons.
func withPersistent(model string, efforts []string) []string {
	if len(efforts) == 0 || slices.Contains(efforts, "persistent") || !OffersPersistent(model) {
		return efforts
	}
	return append(slices.Clone(efforts), "persistent")
}

// HasPersistent reports whether a request for persistent goes to model at
// p as persistent: the model's levels list it (a ChatGPT account's), or it
// is GPT-6.3 Astra at OpenAI's own API with levels known, which magpie's
// list offers it on (withPersistent) unless the user set its levels
// themselves.
func (p Provider) HasPersistent(model string) bool {
	levels := p.Efforts(model)
	if slices.Contains(levels, "persistent") {
		return true
	}
	return len(levels) > 0 && p.TakesPersistent() && OffersPersistent(model) &&
		len(heldSettings().ModelEffortOverrides[p.ID+"/"+model]) == 0
}
