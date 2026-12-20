// Package onep puts the helpers magpie's agents start on one P before
// the other packages' inits run.
//
// The helpers (an agent's MCP servers, its terminal relays, its status
// line) each serve one agent and wait on the gateway, not on a core. On
// GOMAXPROCS's default, a P a core, the goroutines the inits start woke
// idle Ps, and each woken P took a thread of its own that the process
// kept for good: setting one P once the command ran (in run, or in the
// helper's Run) came too late for those. Go inits a package as soon as
// the packages it imports are, in import path order, so this one, which
// imports os and runtime only, runs right after os (28th of 423 in
// v0.1.6959). On a test Mac with 18 cores an idle `magpie mcp memory`
// ran 10-14 threads and 18 MB of footprint with one P set in run, and 6
// threads and 16 MB with one P set here.
package onep

import (
	"os"
	"runtime"
)

func init() {
	if len(os.Args) > 1 && Helper(os.Args[1]) {
		runtime.GOMAXPROCS(1)
	}
}

// Helper tells the commands that run on one P: magpie mcp <server>,
// mcp-helper (tuitools.Command), tui-helper (tuihelper.Command),
// claude-tui-helper, claude-mcp-helper and claude-status-helper
// (claudetui's) and statusline. The names are written out: importing
// their packages would put this init after theirs.
func Helper(cmd string) bool {
	switch cmd {
	case "mcp", "mcp-helper", "tui-helper", "claude-tui-helper", "claude-mcp-helper", "claude-status-helper", "statusline":
		return true
	}
	return false
}
