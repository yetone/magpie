// Package gatewaymode decides whether magpie's own pages show a gateway
// for other computers' agents rather than this computer's agents: the
// browser page of `magpie web` (internal/gui) and the terminal's
// (internal/tui) ask the same question, with the same answer.
package gatewaymode

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// Decide says whether it is in gateway mode, and why: "on" or "off"
// (Settings' choice, settings.GatewayMode), "flag" (the command was
// started with --gateway), "container", "no-agents", or "" (agents here,
// nothing asking for it). Settings' choice wins; with none, a container
// that runs magpie as its app (ContainerApp) is a gateway whatever is
// found in it (a CLI a subscription's sign-in installed there is detected
// as an agent, and can do nothing there), and so is a computer with no
// agent on it (a NAS, a server). container and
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

// ContainerApp says, asked once (a process doesn't move into or out of a
// container), whether magpie is the app its container runs: in a
// container (gateway.InContainer) whose PID 1 is magpie, or starts it
// (tini, docker-init, a shell's -c), as magpie's image and a LazyCat app
// do. Such a container is only a gateway. One that is a machine someone
// logs into is not: an LXC VPS, a cloud server or GPU box that is a
// Docker container, a dev container. Its PID 1 is an init system, sshd or
// a shell, magpie is started from a shell there, and the agents
// installed in it decide, as on any server. WaiooT on X installed eight
// agents with their official scripts on a cloud server and had no Agents
// page in magpie web.
var ContainerApp = sync.OnceValue(func() bool {
	exe, _ := os.Executable()
	return appContainer(gateway.InContainer, "/", os.Getpid() == 1, filepath.Base(exe))
})

// appContainer is ContainerApp for the system under root, box saying
// whether it is a container's, pid1 whether this process is its PID 1,
// and self this program's file name, which a copy of magpie may not have
// as "magpie".
func appContainer(box func() bool, root string, pid1 bool, self string) bool {
	if !box() {
		return false
	}
	if pid1 || gateway.LazyCatURL() != "" {
		return true
	}
	return runsMagpie(root, self)
}

// runsMagpie says whether PID 1's command line under root names magpie
// (or self): as the program, after an init's "--", or in a shell's -c
// script. An unreadable command line (a /proc mounted hidepid) is
// unknown, and a container is taken to be magpie's then, as it was before
// this was asked.
func runsMagpie(root, self string) bool {
	b, err := os.ReadFile(filepath.Join(root, "proc/1/cmdline"))
	if err != nil || len(b) == 0 {
		return true
	}
	for _, arg := range strings.Split(string(b), "\x00") {
		for _, w := range strings.Fields(arg) {
			if n := filepath.Base(w); n == "magpie" || self != "" && n == self {
				return true
			}
		}
	}
	return false
}
