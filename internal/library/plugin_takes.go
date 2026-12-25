package library

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
)

// PluginGap is a kind of a plugin's parts that an agent the plugin is given
// to gets none of, and why.
type PluginGap struct {
	Kind string `json:"kind"` // "skill", "MCP server", "hook", "subagent" or "command"
	Why  string `json:"why"`
}

// PluginTake is what one agent a plugin is given to takes of it.
type PluginTake struct {
	Agent string `json:"agent"`
	// Any is whether it takes a part of it at all
	Any bool `json:"any"`
	// Gaps are the kinds of parts it takes none of
	Gaps []PluginGap `json:"gaps,omitempty"`
}

// PluginTakes is what each agent b is given to takes of it. An agent chosen
// for a plugin isn't always given something: a hook under an event of
// Claude Code's own goes to no other agent, and pi has no hooks at all, so a
// plugin with that hook alone reached one agent of the four its line named
// (ylorn on Discord). It is nil while b is off.
func (v *View) PluginTakes(b PluginView) []PluginTake {
	if b.Plugin == nil || b.Off {
		return nil
	}
	out := []PluginTake{}
	for _, a := range b.Agents {
		t := PluginTake{Agent: a}
		if slices.Contains(b.Native, a) || a == "claude" && b.ClaudeNative != "" || b.whole && (nativeAgent(a) && b.wholeTo(a) || agyTakes(a)) {
			t.Any = true // it has the plugin itself, whole
			out = append(out, t)
			continue
		}
		part := func(kind string, n int, takes bool, why string) {
			switch {
			case n == 0:
			case takes:
				t.Any = true
			default:
				t.Gaps = append(t.Gaps, PluginGap{Kind: kind, Why: why})
			}
		}
		var at *AgentView
		if i := slices.IndexFunc(v.Agents, func(x AgentView) bool { return x.ID == a }); i >= 0 {
			at = &v.Agents[i]
		}
		// one the page doesn't list just now is given its files when it
		// is back: nothing says it takes none
		part("skill", len(b.Skills), at == nil || at.Skills != "", "it has no place for skills")
		part("MCP server", len(b.MCP), at == nil || at.MCP != "", "it has no place for MCP servers")
		hooked, own := false, ""
		for _, h := range v.Hooks {
			if h.Bundle != b.Name || !slices.Contains(b.Hooks, h.Name) {
				continue
			}
			hooked = hooked || slices.Contains(h.Agents, a)
			if own == "" {
				own = hookNot(h.Hook, a)
			}
		}
		part("hook", len(b.Hooks), hooked, own)
		sub := slices.ContainsFunc(v.Subagents, func(s SubagentView) bool {
			return s.Bundle == b.Name && slices.Contains(b.Subagents, s.Name) && slices.Contains(s.Agents, a)
		})
		part("subagent", len(b.Subagents), sub, "magpie gives it no subagents")
		part("command", len(b.Commands), a == "claude", "a plugin's commands go to Claude Code alone")
		// a Pi package's extensions are Pi's, in a project given it
		t.Any = t.Any || len(b.Extensions) > 0 && a == "pi"
		out = append(out, t)
	}
	return out
}

// hookNot is why agent a is given nothing of the plugin's hook h.
func hookNot(h *Hook, a string) string {
	if !slices.Contains(hookAgents, a) {
		return "magpie gives it no hooks"
	}
	if x, ev, ok := strings.Cut(h.Event, ":"); ok && !sameHookFamily(x, a) {
		if h.Matcher != "" {
			return fmt.Sprintf("%s for %q means something to %s alone", ev, h.Matcher, agentName(x))
		}
		return fmt.Sprintf("%s is %s's own event", ev, agentName(x))
	}
	if h.Event == "session-start" {
		if _, err := startMatcher(a, h.Matcher); err != nil {
			return err.Error()
		}
	}
	return "its hooks are switched off for it"
}

// agentName is the name of the agent with that id, or the id.
func agentName(id string) string {
	if a, err := agent.Find(id); err == nil {
		return a.Name
	}
	return id
}
