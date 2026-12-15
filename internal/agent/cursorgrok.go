package agent

// Cursor CLI 2026.12 switches itself to Grok Build 2.x (`cursor-agent
// update --channel grok`, xAI's rename of Cursor): it downloads Grok
// Build's agent host (x.ai/cli/unified/latest, agent-host-2.0.21-<platform>)
// into $GROK_HOME/downloads, links $GROK_HOME/bin/agent-host to it, points
// ~/.local/bin's agent, grok and cursor-agent at that (a cursor-agent.cmd
// naming agent-host.exe in %LOCALAPPDATA%\cursor-agent on Windows), and
// records the switch in grok-switch.json in its config folder ({"schema":1,
// "provider":"cursor-cli","state":"active",...}). The agent host is Grok
// Build: it reads $GROK_HOME/config.toml's [model.*] tables, which the
// Grok Build row writes, and neither cli-config.json nor anything else of
// Cursor CLI's. So one install was two rows, Grok Build (by ~/.grok) and
// Cursor CLI (by cursor-agent and the cli-config.json left from before),
// and the Cursor CLI row's model was one the program never reads (humorce
// on Discord). Once switched, cursor-agent and cli-config.json are no sign
// of Cursor CLI. `cursor-agent update --channel cursor` switches back,
// with a cursor-agent of Cursor's own again.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
)

// cursorConfigDirs are where Cursor CLI keeps its config, as its paths.js
// has it: $CURSOR_CONFIG_DIR, else $XDG_CONFIG_HOME/cursor, else ~/.cursor;
// ~/.cursor too, as a magpie started from the desktop may not have the
// shell's variables.
func cursorConfigDirs(home string) []string {
	var out []string
	if d := strings.TrimSpace(appdir.Getenv("CURSOR_CONFIG_DIR")); d != "" {
		out = append(out, d)
	} else if x := strings.TrimSpace(appdir.Getenv("XDG_CONFIG_HOME")); x != "" {
		out = append(out, filepath.Join(x, "cursor"))
	}
	return append(out, filepath.Join(home, ".cursor"))
}

// cursorSwitchActive reports whether Cursor CLI's grok-switch.json says it
// has switched to Grok Build's agent host. A "pending" switch may not have
// moved the links yet, so only "active" counts.
func cursorSwitchActive(home string) bool {
	for _, dir := range cursorConfigDirs(home) {
		b, err := os.ReadFile(filepath.Join(dir, "grok-switch.json"))
		if err != nil {
			continue
		}
		var r struct {
			Provider string `json:"provider"`
			State    string `json:"state"`
		}
		if json.Unmarshal(b, &r) == nil && r.Provider == "cursor-cli" && r.State == "active" {
			return true
		}
	}
	return false
}

// cursorOnGrok reports whether Cursor CLI here has become Grok Build: no
// cursor-agent of Cursor's own is left, and the one there is runs the
// agent host, or there is none and grok-switch.json says it switched.
func cursorOnGrok(home string) bool {
	first := binAt("cursor-agent")
	if binPast(first, "cursor-agent", provider.CursorRunsGrok) != "" {
		return false
	}
	return first != "" || cursorSwitchActive(home)
}
