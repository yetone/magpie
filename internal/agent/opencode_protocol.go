package agent

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
)

// The protocol OpenCode asks magpie's models on, picked in its row
// (gakiclin1 on X: "能不能设置 Agent 默认的请求协议"). magpie's provider
// was @ai-sdk/openai-compatible alone, every model asked on Chat
// Completions. The gateway serves every model on each of the three APIs
// below, and OpenCode 2 asks the one its provider's package speaks (tried
// with OpenCode 2.3.2 against a fake server):
//   - @ai-sdk/openai-compatible: POST /v1/chat/completions, Bearer;
//   - @ai-sdk/openai: POST /v1/responses, Bearer, prompt_cache_key, a
//     variant's reasoningEffort as reasoning.effort and the body's
//     service_tier as it is;
//   - @ai-sdk/anthropic: POST /v1/messages, x-api-key, cache_control on
//     the prompt, max_tokens the least of the model's output and 32000; a
//     variant's reasoningEffort is dropped, and its body goes as it is, so
//     a level is asked in Anthropic's own words (openCodeMessagesVariant).
// Each sends the session (x-session-affinity, x-session-id).
//
// Unpicked it is as before, Chat Completions. The pick is OpenCode 2's
// alone: OpenCode 1 hands a variant to the package as its options, where
// Messages' thinking has other words, and it isn't tried; a file written
// for OpenCode 1, or for an OpenCode not known, stays on Chat. MiMo Code,
// DevEco Code and Air keep their config's Chat too.

const (
	openCodeResponses = "openai-responses"
	openCodeMessages  = "anthropic-messages"
)

// openCodePackages are the AI SDK packages magpie's provider has in an
// OpenCode config, by the protocol picked ("" for Chat Completions).
var openCodePackages = map[string]string{
	"":                "@ai-sdk/openai-compatible",
	openCodeResponses: "@ai-sdk/openai",
	openCodeMessages:  "@ai-sdk/anthropic",
}

// openCodeProtocolKey is where the stash keeps the protocol picked for
// OpenCode at a place.
func openCodeProtocolKey(at place) string { return at.key("opencode.protocol") }

// openCodeProtocol is the protocol OpenCode at a place asks magpie's
// models on: the one picked for an OpenCode 2, else "" (Chat).
func openCodeProtocol(at place) string {
	if !openCodeTwo(at) {
		return ""
	}
	return openCodePicked(at)
}

// openCodePicked is the protocol picked for OpenCode at a place, whatever
// its version.
func openCodePicked(at place) string {
	v := stashShared()[openCodeProtocolKey(at)]
	if _, ok := openCodePackages[v]; !ok {
		return ""
	}
	return v
}

// openCodeBlockAt is magpie's provider block for the OpenCode config of
// agent id at a place (magpieProviderJSONAt's "opencode" shape), on the
// protocol picked for OpenCode's own.
func openCodeBlockAt(at place, id string) func() any {
	return func() any {
		api := ""
		if id == "opencode" {
			api = openCodeProtocol(at)
		}
		return magpieProviderJSONOn("opencode", at.list(id), at.gw(), api)
	}
}

// openCodeProtocolField is OpenCode's protocol row: shown for an OpenCode
// 2, the pick rewriting magpie's provider where the file has it (write).
func openCodeProtocolField(at place, write func() error) Field {
	return Field{
		Key: "protocol", Label: "protocol", Quiet: true,
		Get: func() string {
			if !openCodeTwo(at) {
				return ""
			}
			return openCodePicked(at)
		},
		Set: func(v string) error {
			if _, ok := openCodePackages[v]; !ok {
				return fmt.Errorf("protocol is %s, %s or empty (OpenAI Chat Completions), not %q", openCodeResponses, openCodeMessages, v)
			}
			if v == openCodePicked(at) {
				return nil
			}
			stash(map[string]string{openCodeProtocolKey(at): v})
			return write()
		},
		Options: func(map[string]string) []Option {
			if at.cold || !openCodeTwo(at) {
				return nil
			}
			return []Option{
				{Value: "", Label: piProtocolNames["openai-completions"], Note: "openai-completions"},
				{Value: openCodeResponses, Label: piProtocolNames[openCodeResponses], Note: openCodeResponses},
				{Value: openCodeMessages, Label: piProtocolNames[openCodeMessages], Note: openCodeMessages},
			}
		},
	}
}

// openCodeModelVariants are the variants of a model of magpie's on the
// protocol api: as openCodeVariants has them, or on Messages each level in
// Anthropic's words, with no fast ones (service_tier is OpenAI's).
func openCodeModelVariants(m catalog.Model, api string) orderedJSON {
	if api != openCodeMessages {
		return openCodeVariants(m.Efforts, m.CodexFast)
	}
	out := orderedJSON{}
	for _, e := range gateway.ByStrength(m.Efforts) {
		if !slices.ContainsFunc(out, func(p jsonPair) bool { return p.k == e }) {
			out = append(out, jsonPair{e, openCodeMessagesVariant(m, e)})
		}
	}
	return out
}

// openCodeOutputMax is the most OpenCode 2 asks a reply to hold, its
// max_tokens with no limit of the model's under it (OUTPUT_TOKEN_MAX).
const openCodeOutputMax = 32000

// openCodeMessagesVariant is a level of model m on Messages, in the body
// OpenCode sends as it is: none turns thinking off; a model asked
// adaptively (gateway.AsksAdaptively, as dsh and Pi ask it) thinks
// adaptively at the level in output_config.effort, a Claude's thinking
// shown summarized as the gateway asks it for one sent a budget; any other
// thinks on the budget the gateway reads the level as, under the
// max_tokens OpenCode sends, which Anthropic needs it below. No
// output_config beside a budget: Sonnet 4.5 and Haiku 4.5 turn it away.
func openCodeMessagesVariant(m catalog.Model, level string) map[string]any {
	switch {
	case level == "none":
		return map[string]any{"thinking": map[string]any{"type": "disabled"}}
	case gateway.AsksAdaptively(m.ID):
		th := map[string]any{"type": "adaptive"}
		if gateway.AdaptiveThinking(m.ID) {
			th["display"] = "summarized"
		}
		return map[string]any{"thinking": th, "output_config": map[string]any{"effort": level}}
	}
	ceiling := openCodeOutputMax
	if out := maxTokens(m); out > 0 && out < ceiling {
		ceiling = out
	}
	return map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": min(gateway.ThinkingBudget(level), ceiling-1)}}
}

// openCodeMessagesOwn is whether opts, a variant's options named id, are
// one magpie writes on Messages (openCodeMessagesVariant) for some model:
// thinking off for none, adaptive at the level id, or the level's budget
// (or one under it, as a model's output caps it). Read so, a variant
// magpie wrote on Messages goes when the pick is another protocol.
func openCodeMessagesOwn(id string, opts map[string]json.RawMessage) bool {
	var th struct {
		Type    string `json:"type"`
		Display string `json:"display"`
		Budget  int    `json:"budget_tokens"`
	}
	var thAll, oc map[string]json.RawMessage
	if json.Unmarshal(opts["thinking"], &th) != nil || json.Unmarshal(opts["thinking"], &thAll) != nil {
		return false
	}
	var effort struct {
		Effort string `json:"effort"`
	}
	if raw, ok := opts["output_config"]; ok && (json.Unmarshal(raw, &oc) != nil || len(oc) != 1 || json.Unmarshal(raw, &effort) != nil) {
		return false
	}
	switch {
	case len(opts) == 1 && id == "none" && th.Type == "disabled" && len(thAll) == 1:
		return true
	case len(opts) == 2 && th.Type == "adaptive" && effort.Effort == id && (len(thAll) == 1 || len(thAll) == 2 && th.Display == "summarized"):
		return true
	case len(opts) == 1 && th.Type == "enabled" && len(thAll) == 2:
		// a level's, not a variant of the user's own name, at no more than
		// the level's budget: magpie writes it, or less under a model's
		// output; one raised above it is the user's
		return slices.Contains(catalog.EffortRank, catalog.EffortLevel(id)) && th.Budget > 0 && th.Budget <= gateway.ThinkingBudget(id)
	}
	return false
}

// openCodeMessagesOwnRaw is openCodeMessagesOwn for a variant's options as
// the file has them.
func openCodeMessagesOwnRaw(id string, raw json.RawMessage) bool {
	var opts map[string]json.RawMessage
	return json.Unmarshal(raw, &opts) == nil && openCodeMessagesOwn(id, opts)
}
