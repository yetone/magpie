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
// offers it on every provider it asks on Responses, a relay's base_url
// too, but Bedrock and Vertex, which don't take "disabled" (model-provider
// capabilities.rs). magpie does the same: a ChatGPT account's list says it
// already, and GPT-6.3 Astra at a key's provider that asks it on
// Responses (OpenAI's own API, a relay, a custom URL) is offered it here
// (lmio07426558 on X: a relay's Astra showed 低 to 最高 and no 持续). A
// model asked on Chat or Anthropic's Messages there can't say it, and
// isn't offered it; one a request reaches on such an API anyway is sent
// its strongest level (the gateway's persistentOn). This is OpenAI's
// models only: magpie's Codex catalog offers Persistent on another
// vendor's model too (codexcat's persistentHere), which the gateway sends
// its own strongest level (fitEffort).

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

// takesPersistent reports whether p asks model on the Responses API, where
// Persistent can be said: a key's provider (not an account, whose list
// says it, nor a plugin's or another magpie's, whose lists are theirs),
// not Bedrock or Vertex, with Responses among the APIs model is asked on
// (APIs: the one the user set, else its list's), or among the APIs p
// speaks where no list says.
func (p Provider) takesPersistent(model string) bool {
	if p.Account != nil || p.IsPlugin() || p.IsRemoteMagpie() || p.IsBedrock() || p.IsVertex() {
		return false
	}
	speaks := p.Speaks()
	apis := p.apisAmong(speaks, model)
	if len(apis) == 0 {
		apis = speaks
	}
	return slices.Contains(apis, Responses)
}

// withPersistent adds Codex's persistent to the levels a list gives a
// model that offers it and reasons, at a provider that asks it on
// Responses (takesPersistent): what its list says, for every reader of
// it (Known, the agents' lists, the provider editor's levels).
func (p Provider) withPersistent(model string, efforts []string) []string {
	if len(efforts) == 0 || slices.Contains(efforts, PersistentEffort) || !OffersPersistent(model) || !p.takesPersistent(model) {
		return efforts
	}
	return append(slices.Clone(efforts), PersistentEffort)
}

// ListedEfforts are the reasoning levels m's list gives it at p
// (EffortsOf), with Persistent where p can send it (withPersistent): the
// levels the provider editor offers to keep.
func (p Provider) ListedEfforts(m catalog.Model) []string {
	return p.withPersistent(m.ID, effortsOf(m))
}

// HasPersistent reports whether a request for persistent goes to model at
// p as persistent: the model's levels list it, as a ChatGPT account's
// list does and magpie's does where p asks it on Responses
// (withPersistent), unless the user set its levels themselves.
func (p Provider) HasPersistent(model string) bool {
	return slices.Contains(p.Efforts(model), PersistentEffort)
}
