package provider

import (
	"slices"
	"strings"
)

// Codex's Ultra and Persistent are levels of Codex's own, not of any API.
// Codex sends Ultra as the entry's multi_agent_reasoning_effort, else max,
// and hands parts of the task to agents of its own; it sends Persistent as
// reasoning effort "disabled" beside its persistent-mode instructions,
// turn budget and deadline (codex-rs openai_models/reasoning_effort.rs,
// core/src/context/world_state/persistent_mode.rs). Another agent asking
// for either gets none of what Codex adds: the gateway sends max for
// ultra and "disabled" for persistent, and the reply names the level sent.
// So Arobotmaster's Infinitary (#10878), offered codex/gpt-6.3-astra's
// ultra and persistent, asked for them and came back "max" and
// "disabled". Only Codex's lists offer them; every other agent's list
// (what magpie writes into it, /v1/models for it, `magpie models <agent>`)
// has the levels an API takes. magpie's own list (no agent) keeps them:
// another magpie that has this one as its provider reads them for its own
// Codex (CatalogWithCodexLevels).
var codexOnlyLevels = []string{"ultra", PersistentEffort}

// CodexLevelsFor reports whether agent's lists offer Codex's own levels
// (codexOnlyLevels): Codex's (a WSL twin's lists are its, ListsFor), and
// magpie's own, which no agent asks.
func CodexLevelsFor(agent string) bool {
	return agent == "" || strings.EqualFold(agent, "codex")
}

// AgentEfforts are efforts as agent's lists offer them: without Codex's
// own levels unless they are Codex's (CodexLevelsFor). efforts itself when
// nothing is taken out, else a list of its own.
func AgentEfforts(agent string, efforts []string) []string {
	if CodexLevelsFor(agent) || !slices.ContainsFunc(efforts, isCodexOnlyLevel) {
		return efforts
	}
	return slices.DeleteFunc(slices.Clone(efforts), isCodexOnlyLevel)
}

func isCodexOnlyLevel(e string) bool { return slices.Contains(codexOnlyLevels, e) }

// forAgentLevels gives each of es, the caller's own entries, its levels as
// agent's lists offer them (AgentEfforts). An entry's levels are shared
// with the catalog's, so one changed gets a list of its own.
func forAgentLevels(agent string, es []Entry) []Entry {
	if CodexLevelsFor(agent) {
		return es
	}
	for i := range es {
		es[i].Efforts = AgentEfforts(agent, es[i].Efforts)
		es[i].Shared = AgentEfforts(agent, es[i].Shared)
	}
	return es
}
