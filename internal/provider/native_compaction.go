package provider

import (
	"fmt"
	"slices"
)

// openCodeGoResponses reports whether p's Responses API is OpenCode Go's,
// which serves normal inference but rejects Codex native compaction with
// HTTP 400 "Context compaction is not enabled for this application." (#10561).
func (p *Provider) openCodeGoResponses() bool {
	return p.Account == nil && (p.Preset == "opencode-go" || openCodeGateway(p.Base(Responses)) == "go")
}

// CarriesCompaction says whether p's wire can carry Codex's own
// compaction (NativeCompaction, #1099): a compaction_trigger asked and a
// sealed compaction item given back, on the Responses API, as Codex sent
// them. A provider of no sign-in with a Responses API does (Sub2API and
// other relays of OpenAI's, OpenAI's own, a remote magpie), as do a
// ChatGPT account and GitHub Copilot, whose GPT models answer on
// Responses. A plugin must explicitly declare support for these items.
func (p *Provider) CarriesCompaction() bool {
	if p.IsPlugin() {
		return p.Account.plugin.Compaction && p.Base(Responses) != ""
	}
	if p.Account != nil {
		return (p.Account.Agent == "codex" || p.Account.Agent == "copilot") && p.Base(Responses) != ""
	}
	// Mistral's and OpenCode Go's Responses APIs take no compaction item
	return p.Base(Responses) != "" && !p.MistralResponses() && !p.openCodeGoResponses()
}

// CompactsOn says whether a Codex compaction for model at p goes to it as
// Codex sent it: the user turned NativeCompaction on, its wire carries
// it, and model is asked on Responses there (Copilot's Claude models are
// not). The gateway also asks whether the model fits Responses as it has
// seen it answer (Server.compactsNatively).
func (p *Provider) CompactsOn(model string) bool {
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
		return fmt.Errorf("%s can't carry Codex's native compaction: a Responses provider or account must support compaction, and plugins must declare it", p.Name)
	}
	p.NativeCompaction = on
	return Save(*p)
}

// NativeCompactionOf says, for many model or group ids an agent's config
// names, whether a compaction asked of it goes to its vendor as the agent
// sent it: a model whose provider CompactsOn it, a group whose every member
// does, as any member may answer (the gateway's nativeCompactionFor, less
// what it has seen keys answer). nil when no provider is set to compact
// natively, as most users have none, so a caller asks nothing per model.
func NativeCompactionOf() func(id string) bool {
	if !slices.ContainsFunc(sharedAll(), func(p Provider) bool { return p.NativeCompaction }) {
		return nil
	}
	find := GroupFinder()
	return func(id string) bool {
		if _, ms, ok := find(id); ok {
			return len(ms) > 0 && !slices.ContainsFunc(ms, func(m Member) bool { return !m.Provider.CompactsOn(m.Model) })
		}
		p, model, _, ok := resolveRef(id)
		return ok && p.CompactsOn(model)
	}
}
