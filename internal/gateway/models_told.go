package gateway

import "net/http"

// A model list tells an agent on this computer everything magpie knows of
// a model, much of it for another magpie that has this one as its
// provider: the magpies it goes through (magpie_via), the provider behind
// a group or a chain (magpie_by), the API it is best asked on and the ones
// it goes on untranslated (magpie_prefers, native_endpoints), how it
// searches the web, the price the owner's Usage page counts it at in
// magpie's words (magpie_price), the Codex tiers the owner's subscription
// is offered (service_tiers), the most its window may be raised to
// (max_context_window) and its name with the owner's name for its provider
// (magpie_label). A caller the gateway is shared with, as routingUntold
// knows it (a gateway key, or another computer: the LAN, Tailscale, a
// tunnel), is told a model in the fields clients read and nothing else
// (an X user sharing magpie, after the routing headers came off, asked
// that /v1/models give a key only what it needs). Another magpie is still
// told all of it, as it is told the routing: its Remote magpie provider
// reads every one of them (magpieLists).
//
// listedFields are those fields, by the clients that read them:
//   - OpenAI's list (the SDKs' Model): id, object, created, owned_by.
//   - Anthropic's (ModelInfo; Claude Code's gateway model discovery):
//     type, display_name, created_at, max_input_tokens, max_tokens.
//   - a model's window, reply limit and what it takes, in the names
//     OpenRouter, models.dev and Catwalk give them, which Cline, Kilo,
//     Crush, Cherry Studio and kin read: context_window, context_length,
//     max_output_tokens, reasoning, reasoning_levels,
//     supported_reasoning_levels, tool_call, supported_parameters,
//     modalities, output_modalities, pricing (OpenRouter's, which
//     cleary5779's agent shows a call's cost from).
//   - which kind a model is, for a list asked ?kind= and Cherry Studio's
//     new-api reading: kind, supported_endpoint_types.
//   - an agent's own fields, each set only for it: Claude Desktop's
//     description, anthropic_family_tier, is_family_default and
//     supports_1m; Cursor Private Inference's api_types and capabilities;
//     DeepSeek Harness's name, which every other row with a display_name
//     has the same (namedAsShown).
var listedFields = map[string]bool{
	"id": true, "object": true, "created": true, "owned_by": true,
	"type": true, "display_name": true, "created_at": true, "max_input_tokens": true, "max_tokens": true,
	"context_window": true, "context_length": true, "max_output_tokens": true,
	"reasoning": true, "reasoning_levels": true, "supported_reasoning_levels": true,
	"tool_call": true, "supported_parameters": true, "modalities": true, "output_modalities": true, "pricing": true,
	"kind": true, "supported_endpoint_types": true,
	"description": true, "anthropic_family_tier": true, "is_family_default": true, "supports_1m": true,
	"api_types": true, "capabilities": true, "name": true,
}

// listTrimmed: r's caller is told a model in listedFields alone, as it
// isn't told the routing (routingUntold): it isn't an agent on this
// computer with no key (ownCaller), nor another magpie (magpieLists).
func listTrimmed(r *http.Request) bool {
	return !ownCaller(r) && !magpieLists(r)
}

// magpieLists is whether r is another magpie asking for its Remote magpie
// provider's list, by its User-Agent: the list is fetched as every list
// is (catalog's fetchPage), as "magpie" with no version, and its requests
// as "magpie/<version>" (magpieAsks).
func magpieLists(r *http.Request) bool {
	return r.Header.Get("User-Agent") == "magpie" || magpieAsks(r)
}

// toldModels takes every field but listedFields off rows, the models a
// list or a lookup answers r with, when r is listTrimmed. Every route that
// answers a model in /v1/models' fields comes through here: the list
// (listModels, the chat models of every agent's shape, the image, video,
// embedding, rerank and decision models) and one model by its id (model).
// The others are already in a client's own shape and name nothing
// magpie's: Gemini's /v1beta/models, Ollama's /api/tags and /api/show,
// Muse's, Antigravity's and OpenCode's lists, the chat page's, and
// Codex's catalog.
func toldModels(r *http.Request, rows ...map[string]any) {
	if !listTrimmed(r) {
		return
	}
	for _, m := range rows {
		for k := range m {
			if !listedFields[k] {
				delete(m, k)
			}
		}
	}
}
