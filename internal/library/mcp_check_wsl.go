package library

// A command that an agent in WSL starts runs in its distro: `node
// /home/me/tools/x.js` is a Linux program there, which on Windows is
// another node or none at all (loong on Discord: a server his agents in
// WSL start fine was checked on Windows, where it "exited (1)"). So the
// check starts a command where the agents given it start it: on this
// machine for its own agents, and through wsl.exe (wslrun, as magpie runs
// a distro's Claude Code) in each distro whose agents have it.

import (
	"context"
	"os/exec"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/wslrun"
)

// wslCommand starts a check's command in t's distro; a var for tests.
var wslCommand = func(ctx context.Context, t wslrun.Tool, args ...string) *exec.Cmd {
	return t.Command(ctx, args...)
}

// checkSides are where s's command is checked: "" for this machine, a
// distro's name for its agents there, this machine first. Everything is
// checked here for a server no agent has, with no WSL to start one in or
// Settings' Detect agents in WSL off, and for a Windows program (magpie's
// own image server, the one an agent in WSL is given, which runs on
// Windows whoever starts it). An agent in WSL the router gives s to
// (viaHub) has it started here too, by the hub. Nothing here asks WSL
// anything.
func checkSides(s *Server) []string {
	here := false
	var distros []string
	var hubbed func(id string) bool
	for _, id := range s.Agents {
		_, d, ok := strings.Cut(id, "@wsl:")
		if ok && d != "" && hubbed == nil {
			hubbed = viaHub(s)
		}
		if !ok || d == "" || hubbed(id) {
			here = true
		} else if !slices.Contains(distros, d) {
			distros = append(distros, d)
		}
	}
	if len(distros) == 0 || !wslrun.On || windowsPath.MatchString(s.Command) || settings.Shared().NoWSLAgents {
		return []string{""}
	}
	slices.Sort(distros)
	if here {
		return append([]string{""}, distros...)
	}
	return distros
}

// viaHub is whether the router gives s to agent id: the agent was given
// magpie's one entry in place of its servers (Applied, as sync wrote it),
// and s is among those behind it (inHub). The hub starts such a server
// on this machine (dialHub), wherever the agent runs, so a Windows command
// given to agents in WSL through the router (loong on Discord: `cmd /c
// D:\…`, `wsl -d ubuntu …`) is checked on Windows, not in their distro,
// where it was "not found". An agent the router can't be given, one with
// a `magpie` entry of its own, or magpie's own image server (given in its
// distro), still starts it itself. Read once a server has an agent in WSL;
// a library that can't be read is the agents' own sides, as before.
func viaHub(s *Server) func(id string) bool {
	no := func(string) bool { return false }
	if s.Hub == HubDirect {
		return no
	}
	l, err := readSaved()
	if err != nil || !l.MCPHub || l.server(HubEntry) != nil {
		return no
	}
	return func(id string) bool {
		a := l.Applied[id]
		return inHub(s, id) && a != nil && slices.Contains(a.MCP, HubEntry)
	}
}
