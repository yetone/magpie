package provider

import (
	"fmt"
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

// takesPersistent reports whether magpie offers Persistent at p by itself
// on a model it knows for one that has it: where it can be said
// (CanSayPersistent), but not on Bedrock or Vertex, as Codex.
func (p *Provider) takesPersistent(model string) bool {
	return !p.IsBedrock() && !p.IsVertex() && p.CanSayPersistent(model)
}

// persistentStandIn reports whether Codex is offered Persistent on model at
// p though p's list doesn't say it: a GPT Astra that has it at OpenAI,
// served by an account of another vendor (Copilot) or by a plugin (Devin),
// whose backend has no word for it. Its request goes at the model's
// strongest level, as another vendor's model's does (fitEffort), and
// Codex does the rest of the mode itself (codexcat.persistentHere):
// DeepSeek was offered it and Copilot's GPT-6.3 Astra wasn't
// (yuushabu_buyinn on X). Not a model whose levels aren't known, which
// would be sent "disabled" (the gateway's fitFor), nor a key's provider,
// where the user unticks it, nor another magpie, whose list says.
func persistentStandIn(p Provider, model string) bool {
	if p.IsRemoteMagpie() || !p.IsPlugin() && (p.Account == nil || p.Account.Agent == "codex") {
		return false
	}
	return OffersPersistent(p.OwnModelID(model)) && len(p.Efforts(model)) > 0
}

// SetsPersistent reports whether p is a provider whose models the user may
// give Persistent themselves (MiPoNianYou on X: a custom provider's Astra
// had none, and magpie lowered it to max): a key's, not an account, whose
// list says it, nor a plugin's or another magpie's, whose lists are theirs.
func (p *Provider) SetsPersistent() bool {
	return p.Account == nil && !p.IsPlugin() && !p.IsRemoteMagpie()
}

// CanSayPersistent reports whether Persistent can be said of model at p: a
// key's provider asking it on the Responses API, the one with a word for
// it. Responses is among the APIs model is asked on (APIs: the one the
// user set, else its list's), or among those p speaks where no list says.
func (p *Provider) CanSayPersistent(model string) bool {
	if !p.SetsPersistent() {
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
func (p *Provider) withPersistent(model string, efforts []string) []string {
	if len(efforts) == 0 || slices.Contains(efforts, PersistentEffort) || !OffersPersistent(model) || !p.takesPersistent(model) {
		return efforts
	}
	return append(slices.Clone(efforts), PersistentEffort)
}

// ListedEfforts are the reasoning levels m's list gives it at p
// (EffortsOf), with Persistent where p can send it (withPersistent): the
// levels the provider editor offers to keep.
func (p *Provider) ListedEfforts(m catalog.Model) []string {
	return p.withPersistent(m.ID, effortsOf(m))
}

// HasPersistent reports whether a request for persistent goes to model at
// p as persistent: the model's levels list it, as a ChatGPT account's
// list does and magpie's does where p asks it on Responses
// (withPersistent), or the user's own do, given by hand (HandLevels).
func (p *Provider) HasPersistent(model string) bool {
	return slices.Contains(p.Efforts(model), PersistentEffort)
}

// HandLevels are the levels the user may give p's model by hand: Levels,
// and Persistent last where it can be said (CanSayPersistent), whatever
// the model is called: a relay names its Astra as it likes. Shared: not
// to be changed.
func (p *Provider) HandLevels(model string) []string {
	if p.CanSayPersistent(model) {
		return anyLevels
	}
	return Levels
}

// anyLevels are the levels settings may hold of a model by the user's word.
var anyLevels = append(slices.Clone(Levels), PersistentEffort)

// Sayable is levels, set by hand, without Persistent where p is a key's
// provider that doesn't ask model on Responses (any more): its API was
// changed after. An account's are as its list says.
func (p *Provider) Sayable(model string, levels []string) []string {
	if !slices.Contains(levels, PersistentEffort) || !p.SetsPersistent() || p.CanSayPersistent(model) {
		return levels
	}
	return slices.DeleteFunc(slices.Clone(levels), func(l string) bool { return l == PersistentEffort })
}

// notHandLevel says why l can't be given to p's model by hand.
func (p *Provider) notHandLevel(model, l string) error {
	if strings.EqualFold(strings.TrimSpace(l), PersistentEffort) {
		if !p.SetsPersistent() {
			return fmt.Errorf("persistent is set on a provider you added by its key; %s's list says which of its models have it", p.ID)
		}
		return fmt.Errorf("persistent can be said on the Responses API only, and %s/%s isn't asked on it", p.ID, model)
	}
	return fmt.Errorf("%q is not a reasoning level (they are %s)", l, strings.Join(p.HandLevels(model), ", "))
}
