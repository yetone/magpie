package provider

import (
	"context"
	"crypto/sha256"
	"strings"
)

// Mistral serves the Responses API beside its Chat Completions, at the same
// base (https://docs.mistral.ai/api/endpoint/responses, a preview): a
// Responses client (Codex) is relayed there as it is instead of
// translated to Chat (uk.jent on Discord). What it takes is narrower than
// OpenAI's (its client-python CreateResponseRequest): function and
// namespace tools alone, messages, function calls, their outputs and
// reasoning alone as input, nothing stored (store false only), and no
// background, truncation or logprobs; the gateway translates or fits a
// request past that (mistral_responses.go there).
//
// Only a Studio key's requests go there. A Vibe plan's key has its Chat
// completions carry call_source (mistral_vibe.go), and nothing says
// Mistral's Responses API serves or bills such a key as its Chat does, so
// its requests stay on Chat; so does a key whoami hasn't placed. The Mistral preset's
// Responses URL is there to use once whoami has said "api"
// (mistralResponsesHeld), asked on a Responses request's way in
// (MistralKindAsked).

// mistralBase is the Mistral preset's API base, Chat's and Responses'.
const mistralBase = "https://api.mistral.ai/v1"

// mistralResponsesHeld is a Mistral preset's provider whose Responses API
// isn't for its key: one whoami hasn't told as a Studio key's ("api"),
// a Vibe key's included. Base gives it no Responses URL, so every
// request, probe and list asks Chat, as before the preset had one.
func (p Provider) mistralResponsesHeld() bool {
	if p.Preset != "mistral" || p.Account != nil || p.Responses == "" {
		return false
	}
	k, ok := mistralKeyKinds.Load(sha256.Sum256([]byte(p.Key)))
	return !ok || k.(string) != mistralAPIKey
}

// MistralKindAsked has whoami asked the kind of a Mistral preset key not
// placed yet, as a Chat request of it asks (VibeAttributed), for a
// Responses request: once the key is a Studio key's, the request goes on
// Mistral's Responses API. Only a key that goes to Mistral itself is
// asked; any other provider is left as it is.
func (p Provider) MistralKindAsked(ctx context.Context) {
	if p.Preset != "mistral" || p.Account != nil || p.Key == "" || p.Responses == "" {
		return
	}
	mistralKindOf(ctx, p.Key, HostOf(p.Responses) == "api.mistral.ai")
}

// mistralResponsesFilled gives a Mistral preset's provider saved before the
// preset had its Responses URL (normalize) Mistral's, where its Chat is
// Mistral's own: one pointed at another address keeps what it has.
func (p *Provider) mistralResponsesFilled() {
	if p.Preset != "mistral" || p.Account != nil || p.Responses != "" {
		return
	}
	if strings.EqualFold(openAIBase(p.Chat), mistralBase) {
		p.Responses = mistralBase
	}
}

// MistralResponses is a key's provider whose Responses API is Mistral's:
// the preset's, or one at api.mistral.ai. It has no Responses WebSocket
// (TakesSocket), keeps no response for a turn to follow, and carries
// no Codex compaction (CarriesCompaction): it takes no item but the
// first ones.
func (p Provider) MistralResponses() bool {
	return p.Account == nil && (p.Preset == "mistral" || HostOf(p.Responses) == "api.mistral.ai")
}
