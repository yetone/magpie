package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gatewaymode"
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
// windows show everything whatever it says. On by itself for no agent
// found here ("no-agents"), it keeps the Agents page: a server whose
// agents aren't installed yet is where they will be, and that page says
// how to install each (WaiooT on X: magpie web on a cloud server, to take
// over its agents as the app does, had no Agents page to start from).
//
// Settings' choice (settings.GatewayMode, "on" or "off") wins; with none,
// `magpie web --gateway` turns it on, and so do a magpie web in a
// container that runs it as its app and one with no agent on its machine
// (a NAS). Such a container is a gateway whatever is found in it: a CLI a
// subscription's sign-in installed there (Cursor's cursor-agent, Devin's)
// is detected as an agent, and the Docker page showed Agents, which can do
// nothing there (meili145 on X). A container that is a machine someone
// logs into (an LXC VPS, a cloud server that is a Docker container) is
// not one (gatewaymode.ContainerApp): the agents installed there decide,
// as on any server (WaiooT on X). Settings › General turns it off again,
// which brings the pages back.

// WebGateway is `magpie web --gateway`'s.
var WebGateway atomic.Bool

// webPage is set once the page is served by `magpie web`: settingsState,
// which has no Windows, tells the page its gateway mode by it.
var webPage atomic.Bool

// gatewayMode says whether the page is in gateway mode, and why
// (gatewaymode.Decide, which the TUI asks too): "" for the app's windows,
// which show everything.
func gatewayMode(web bool) (bool, string) {
	if !web {
		return false, ""
	}
	return gatewaymode.Decide(WebGateway.Load(), containerKept, agentsHere)
}

// stateGatewayMode is gatewayMode for a state read that found the
// agents it counts (found), which the page reads on every focus and after
// every change: a page that opened in gateway mode as no agent was here
// leaves it once one is installed, and goes back to it once the last is
// gone, without a reload. Only Settings' read said so before, and a page
// opened on a server before DSH was installed there kept Agents hidden,
// while the terminal opened after showed it (sppp on Discord). nil when
// not web: the app's windows have no gateway mode. found spares the look
// for agents when the read listed one. why is gatewayMode's, while on:
// "no-agents" keeps the Agents page, which says how to install one.
func stateGatewayMode(web bool, found int) (*bool, string) {
	if !web {
		return nil, ""
	}
	on, why := gatewaymode.Decide(WebGateway.Load(), containerKept, func() bool { return found > 0 || agentsHere() })
	if !on {
		why = ""
	}
	return &on, why
}

// agentsHere and containerKept are gatewaymode's; a test's own.
var (
	agentsHere    = gatewaymode.AgentsHere
	containerKept = gatewaymode.ContainerApp
)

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
	on := gatewayModeKept()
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
// sandbox) is looked at afresh. It is asked on every read of a session
// (ownSessionsOff), ~50,000 times as the Sessions page warms up: HOME and
// PATH are compared as they are, since joining them made a copy of PATH
// each time (44 MB of a warm-up's 613 MB on a test Mac).
var agentsSeen struct {
	sync.Mutex
	at         time.Time
	home, path string // the HOME and PATH it was looked for in
	here       bool
}

func agentsHereKept() bool {
	agentsSeen.Lock()
	defer agentsSeen.Unlock()
	home, path := os.Getenv("HOME"), os.Getenv("PATH")
	if agentsSeen.at.IsZero() || agentsSeen.home != home || agentsSeen.path != path || time.Since(agentsSeen.at) > 30*time.Second {
		agentsSeen.here, agentsSeen.at, agentsSeen.home, agentsSeen.path = agentsHere(), time.Now(), home, path
	}
	return agentsSeen.here
}

func init() {
	f := ownSessionsOff
	sessions.OwnOff.Store(&f)
	// the browser page in gateway mode ticks a skill or the prompts for
	// no agent: a magpie that uses this one's Library gives them to its own
	library.NoAgentsShown = func() bool { on, _ := gatewayMode(true); return on }
	// request content is off by default in gateway mode (TuChuan9527 on
	// X; gateway/request_text.go)
	g := gatewayModeKept
	gateway.InGatewayMode.Store(&g)
}

// gatewayModeKept is ownSessionsOff without its side effect, for the
// gateway's request content (gateway.InGatewayMode), asked on each
// request: settings first, then the look for agents kept a while.
func gatewayModeKept() bool {
	if !webPage.Load() {
		return false
	}
	on, _ := gatewaymode.Decide(WebGateway.Load(), containerKept, agentsHereKept)
	return on
}
