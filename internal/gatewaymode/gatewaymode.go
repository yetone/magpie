// Package gatewaymode decides whether magpie's own pages show a gateway
// for other computers' agents rather than this computer's agents: the
// browser page of `magpie web` (internal/gui) and the terminal's
// (internal/tui) ask the same question, with the same answer.
package gatewaymode

import (
	"slices"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// Decide says whether it is in gateway mode, and why: "on" or "off"
// (Settings' choice, settings.GatewayMode), "flag" (the command was
// started with --gateway), "container", "no-agents", or "" (agents here,
// nothing asking for it). Settings' choice wins; with none, a container is
// a gateway whatever is found in it (a CLI a subscription's sign-in
// installed there is detected as an agent, and can do nothing there), and
// so is a computer with no agent on it (a NAS, a server). container and
// agentsHere are asked only when the answer needs them, in that order:
// each can be slow.
func Decide(flag bool, container, agentsHere func() bool) (bool, string) {
	switch m := settings.Shared().GatewayMode; m {
	case "on", "off":
		return m == "on", m
	}
	if flag {
		return true, "flag"
	}
	if container() {
		return true, "container"
	}
	if !agentsHere() {
		return true, "no-agents"
	}
	return false, ""
}

// AgentsHere says whether an agent is found on this computer, stopping at
// the first: each agent's check can read app bundles and ask Spotlight.
// WSL's agents are those last listed, so a hung wsl.exe holds nothing.
func AgentsHere() bool { return slices.ContainsFunc(agent.AllKnown(), (*agent.Agent).Detected) }

// InContainer is gateway.InContainer asked once: a process doesn't move
// into or out of a container.
var InContainer = sync.OnceValue(gateway.InContainer)
