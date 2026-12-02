package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// Gateway mode (Player on Discord): `magpie web` on a server that is only
// the gateway for other machines' agents shows what such a gateway needs —
// Providers, Gateway, Routing, Usage, Sessions, Plugins, Settings and the
// Library's MCP servers with the router (treeman_26897) — and leaves out
// what is this machine's agents' (Agents, the Library's other tabs, the settings
// written into agents' files) and its desktop's (the tray, the Dock, open
// at login, notifications). It is the browser page's alone: the app's
// windows show everything whatever it says.
//
// Settings' choice (settings.GatewayMode, "on" or "off") wins; with none,
// `magpie web --gateway` turns it on, and so do a magpie web in a
// container and one with no agent on its machine (a NAS). A container is
// a gateway whatever is found in it: a CLI a subscription's sign-in
// installed there (Cursor's cursor-agent, Devin's) is detected as an
// agent, and the Docker page showed Agents, which can do nothing there
// (meili145 on X). Settings › General turns it off again, which brings
// the pages back.

// WebGateway is `magpie web --gateway`'s.
var WebGateway atomic.Bool

// webPage is set once the page is served by `magpie web`: settingsState,
// which has no Windows, tells the page its gateway mode by it.
var webPage atomic.Bool

// gatewayMode says whether the page is in gateway mode, and why: "on" or
// "off" (Settings' choice), "flag" (magpie web --gateway), "container",
// "no-agents", or "" (the app's windows, or magpie web on a machine with
// agents).
func gatewayMode(web bool) (bool, string) {
	if !web {
		return false, ""
	}
	switch m := settings.Shared().GatewayMode; m {
	case "on", "off":
		return m == "on", m
	}
	if WebGateway.Load() {
		return true, "flag"
	}
	if containerKept() {
		return true, "container"
	}
	if !agentsHere() {
		return true, "no-agents"
	}
	return false, ""
}

// agentsHere says whether an agent is found on this computer, stopping at
// the first: each agent's check can read app bundles and ask Spotlight.
// WSL's agents are those last listed: a hung wsl.exe doesn't hold the
// Sessions page (sessions.Dirs asks this). A test's own.
var agentsHere = func() bool { return slices.ContainsFunc(agent.AllKnown(), (*agent.Agent).Detected) }

// containerKept is inContainer asked once: a process doesn't move into or
// out of a container, and ownSessionsOff asks on every read of a session.
// A test's own.
var containerKept = sync.OnceValue(func() bool { return inContainer() })

// gatewayModeRoutes: POST /api/settings/gateway-mode {"mode": "on" | "off"
// | ""} sets Settings' choice, "" leaving it to magpie again.
func gatewayModeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/gateway-mode", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Mode string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if in.Mode != "" && in.Mode != "on" && in.Mode != "off" {
			fail(rw, fmt.Errorf("gateway mode is on, off or \"\" (automatic), not %q", in.Mode))
			return
		}
		s := settings.Load()
		s.GatewayMode = in.Mode
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		// the Sessions page lists this computer's agents' sessions, or
		// stops, at once (ownSessionsOff)
		ownSessionsOff()
		forgetOwnSessions()
		writeJSON(rw, settingsState())
	})
}

// ownSessionsOff is gatewayMode as the sessions' gate asks it
// (sessions.OwnOff; paultian on Discord): in gateway mode the Sessions page
// and Usage › Sessions list what came through this gateway, never this
// computer's own agents' session files, which a machine put in gateway
// mode with agents installed still listed. It is asked on every read of a
// session, so it reads the shared settings and an agents look kept a while
// (agentsHereKept) rather than gatewayMode's own. When its answer turns,
// what was read under the other answer is dropped (ownTurned).
func ownSessionsOff() bool {
	on := false
	if webPage.Load() {
		switch settings.Shared().GatewayMode {
		case "on":
			on = true
		case "off":
		default:
			on = WebGateway.Load() || containerKept() || !agentsHereKept()
		}
	}
	ownTurned(on)
	return on
}

// ownWas is ownSessionsOff's last answer: 0 none yet, 1 off, 2 on.
var ownWas atomic.Int32

// ownTurned drops the sessions read, and the stats made, under the other
// answer, off the caller's goroutine: the gate is asked under the
// sessions' own lock, which Reset takes.
func ownTurned(on bool) {
	v := int32(1)
	if on {
		v = 2
	}
	if was := ownWas.Swap(v); was != 0 && was != v {
		go forgetOwnSessions()
	}
}

func forgetOwnSessions() {
	sessions.Reset()
	forgetStats()
}

// agentsHereKept is agentsHere looked at most every half minute: it looks
// for every agent's files and commands. Another HOME or PATH (a test's
// sandbox) is looked at afresh.
var agentsSeen struct {
	sync.Mutex
	at   time.Time
	on   string // the HOME and PATH it was looked for in
	here bool
}

func agentsHereKept() bool {
	agentsSeen.Lock()
	defer agentsSeen.Unlock()
	on := os.Getenv("HOME") + "\x00" + os.Getenv("PATH")
	if agentsSeen.at.IsZero() || agentsSeen.on != on || time.Since(agentsSeen.at) > 30*time.Second {
		agentsSeen.here, agentsSeen.at, agentsSeen.on = agentsHere(), time.Now(), on
	}
	return agentsSeen.here
}

func init() {
	f := ownSessionsOff
	sessions.OwnOff.Store(&f)
	// the browser page in gateway mode ticks a skill or the prompts for
	// no agent: a magpie that uses this one's Library gives them to its own
	library.NoAgentsShown = func() bool { on, _ := gatewayMode(true); return on }
}
