package provider

import (
	"fmt"
	"slices"
	"strings"
)

// openCodeGoResponses reports whether p points at OpenCode Go's Responses API,
// which serves normal inference but rejects Codex native compaction with
// HTTP 400 "Context compaction is not enabled for this application." (#10561).
func (p Provider) openCodeGoResponses() bool {
	if p.Preset == "opencode-go" || p.ID == "opencode-go" {
		return true
	}
	base := strings.ToLower(p.Base(Responses))
	return strings.Contains(base, "opencode.ai/zen/go") || strings.Contains(base, "opencode.ai/inference/go")
}

// CarriesCompaction says whether p's wire can carry Codex's own
// compaction (NativeCompaction, #1099): a compaction_trigger asked and a
// sealed compaction item given back, on the Responses API, as Codex sent
// them. A provider of no sign-in with a Responses API does (Sub2API and
// other relays of OpenAI's, OpenAI's own, a remote magpie), as do a
// ChatGPT account and GitHub Copilot, whose GPT models answer on
// Responses. Another signed-in agent's, or a plugin's, is asked in its own
// client's format, which has no such item.
func (p Provider) CarriesCompaction() bool {
	if p.Account != nil {
		return !p.IsPlugin() && (p.Account.Agent == "codex" || p.Account.Agent == "copilot") && p.Base(Responses) != ""
	}
	// Mistral's and OpenCode Go's Responses APIs take no compaction item
	return p.Base(Responses) != "" && !p.MistralResponses() && !p.openCodeGoResponses()
}

// CompactsOn says whether a Codex compaction for model at p goes to it as
// Codex sent it: the user turned NativeCompaction on, its wire carries
// it, and model is asked on Responses there (Copilot's Claude models are
// not). The gateway also asks whether the model fits Responses as it has
// seen it answer (Server.compactsNatively).
func (p Provider) CompactsOn(model string) bool {
	if !p.NativeCompaction || !p.CarriesCompaction() {
		return false
	}
	apis := p.APIs(model)
	return apis == nil && !p.NamedOnlyOn(Responses) || slices.Contains(apis, Responses)
}

// SetNativeCompaction turns a provider's native compaction on or off
// (Provider.NativeCompaction). One whose wire can't carry it is refused
// turning it on.
func SetNativeCompaction(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if on && !p.CarriesCompaction() {
		return fmt.Errorf("%s can't carry Codex's native compaction: only a provider with a Responses API, a ChatGPT account or GitHub Copilot can", p.Name)
	}
	p.NativeCompaction = on
	return Save(*p)
}
