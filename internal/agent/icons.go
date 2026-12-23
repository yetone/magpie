package agent

import (
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Every model in a picker carries its vendor's real logo. A models.dev
// provider id maps through the presets; a model id the presets do not
// cover is recognised by its family name. Anything else has no icon at
// all, never a made-up one.

// byFamily pairs a model id prefix with the vendor logo it belongs to.
var byFamily = []struct{ prefix, icon string }{
	{"claude", "claude-color"},
	{"gpt", "openai"}, {"o1", "openai"}, {"o3", "openai"}, {"o4", "openai"}, {"codex", "openai"},
	{"gemini", "gemini-color"}, {"gemma", "gemini-color"},
	{"deepseek", "deepseek-color"},
	{"grok", "xai"},
	{"kimi", "kimi"}, {"moonshot", "kimi"},
	{"glm", "zhipu-color"},
	{"qwen", "qwen-color"}, {"qwq", "qwen-color"},
	{"mistral", "mistral-color"}, {"codestral", "mistral-color"}, {"devstral", "mistral-color"}, {"magistral", "mistral-color"},
	{"minimax", "minimax-color"},
	{"mimo", "mimocode"}, {"xiaomi", "mimocode"},
	{"step", "stepfun"},
}

// byVendor is the logo of the maker Bedrock's ids name before a model
// (anthropic.claude-opus-5-5, zai.glm-5), for the makers byFamily has a
// logo of. Amazon, Meta, NVIDIA and Writer have none there, as their
// models on any other provider don't.
var byVendor = map[string]string{
	"anthropic": "claude-color", "openai": "openai", "google": "gemini-color", "deepseek": "deepseek-color", "xai": "xai",
	"moonshotai": "kimi", "moonshot": "kimi", "zai": "zhipu-color", "qwen": "qwen-color", "mistral": "mistral-color", "minimax": "minimax-color",
}

// providerIcon is the logo of a models.dev provider itself, which for one
// serving other vendors' models (GitHub Copilot) is none of theirs.
func providerIcon(catalogID string) string {
	if ic := provider.IconForCatalog(catalogID); ic != "" {
		return ic
	}
	switch catalogID {
	case "github-copilot":
		return "githubcopilot"
	case "openai-codex": // Pi's and omp's ChatGPT sign-in
		return providerIcon("openai")
	}
	return ""
}

// modelIcon names the bundled logo for a model, given the models.dev
// provider it came from (may be empty) and its id.
func modelIcon(catalogID, modelID string) string {
	if catalogID != "" {
		if ic := provider.IconForCatalog(catalogID); ic != "" {
			return ic
		}
	}
	id := strings.ToLower(modelID)
	if _, rest, ok := strings.Cut(id, "/"); ok { // "vendor/model" on relays
		id = rest
	}
	for _, f := range byFamily {
		if strings.HasPrefix(id, f.prefix) {
			return f.icon
		}
	}
	// Bedrock's ids name the maker before the model, an inference profile's
	// its geography before that (global.anthropic.claude-fable-5-2, #11164).
	// Only a maker's whole name counts: gpt-6.3, qwen3.5 and the like have a
	// "." of their own, and nothing is cut there
	if rest, ok := catalog.Unprofiled(id); ok {
		id = rest
	}
	vendor, _, _ := strings.Cut(id, ".")
	return byVendor[vendor]
}

// ownSubIcons is how a picker of agent's draws a model of the subscription
// that agent is itself signed in to (provider.Account.Agent: ChatGPT's
// codex/… in Codex's, Claude Code's claude/… in Claude Code's): with its
// maker's mark, the one the agent's own list gives the same model, the
// subscription's logo heading its group in the rail. Drawn with the
// subscription's logo (the Codex app's), one GPT model showed two marks in
// Codex's row, its own list's OpenAI one on the model and the Codex app's on
// the subagent model, and both in the one group of Codex's picker
// (keshen754041 on X). Any other provider's rows keep its logo; a model of
// no known maker keeps the subscription's.
func ownSubIcons(p *provider.Provider, model string) (icon, group string) {
	if ic := modelIcon("", model); ic != "" {
		return ic, p.Icon
	}
	return p.Icon, ""
}

// ModelIcon is the logo of a model's maker, known by its id's (or name's)
// family alone; "" when it isn't one of them.
func ModelIcon(model string) string { return modelIcon("", model) }
