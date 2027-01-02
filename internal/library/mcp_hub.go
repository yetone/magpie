package library

// The MCP hub (#2679): with the Library's switch on (MCPHub), an agent
// that can reach a streamable HTTP server is given one, magpie's own, at
// gateway.HubMCPPath<agent>, in place of the library's servers ticked for
// it; the gateway lists their tools as one server's and hands each call on
// to the server it is of (gateway/hub_mcp.go). The servers are run here:
//
//   - a command is started once, for every agent, as the check starts it
//     (startServer: in home, with PWD, magpie's environment with the
//     login shell's PATH, the server's own variables with ${NAME}
//     expanded), the first time a tool of it is listed or called; it is
//     ended once no call has used it for hubIdle (or its own IdleTimeout;
//     never with KeepAlive), and started again when
//     next used, or when it ended by itself. Its stdin is magpie's: a
//     magpie that dies without ending it closes it, which ends an MCP
//     server, and on Windows its job ends with magpie.
//   - a URL is reached as the check reaches it, with magpie's sign-in
//     (httpSession), or over its event stream (SSE).
//
// magpie's own image server saves into the calling agent's project, which
// a server started once for every agent can't ask its client for: the
// gateway asks the agent for its roots on each call (gateway.HubCaller)
// and the call carries them to it, in _meta (imageMeta). An agent in WSL
// is given it directly still, run in the distro, whose paths it takes.
// magpie's memory server (isMemory) is sent the same, for the project and
// the agent a memory is kept for, and so is Magpie Artifacts' publish, for
// the agent and folder a version is kept with (wantsCaller). A
// server the user keeps direct (Server.Hub, #4382) is each agent's own
// too: a command that reads its project from the folder it starts in, or
// keeps a session's state. What a server lists is kept until it says its
// tools changed, or the server is edited.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/proc"
)

func init() { gateway.MCPHub = theHub{} }

// HubEntry is the name of the one entry the hub is given to an agent by.
const HubEntry = gateway.HubEntry

// hubIdle is how long a server the hub started is kept with no call.
var hubIdle = 10 * time.Minute

// SetMCPHub turns the hub on or off: on, each agent that can reach it is
// given magpie's one entry in place of its servers; off, their own entries
// again, and the servers the hub started are ended.
func SetMCPHub(on bool) (*Result, error) {
	res, err := change(func(l *Library) error {
		l.MCPHub = on
		return nil
	})
	if err == nil && !on {
		hubStopAll()
	}
	return res, err
}

// HubDirect is Server.Hub for a server the hub leaves out: each agent
// given it keeps its own entry, as with the hub off (#4382).
const HubDirect = "direct"

// inHub is whether the hub gives s to agent id: every server but one the
// user keeps direct (Server.Hub), and Image, Artifacts and Vision for an agent
// in WSL, which run through interop with its distro's paths (mcpFile.side).
func inHub(s *Server, id string) bool {
	return s.Hub != HubDirect && (!usesWSLPaths(s) || !strings.Contains(id, "@wsl:"))
}

// ServerHub shares a server through the hub, or keeps it each agent's own
// entry (direct); the agents are written again at once, so the entry it
// had the other way goes.
func ServerHub(name string, direct bool) (*Result, error) {
	return changeMCP(func(l *Library) error {
		s := l.server(name)
		if s == nil {
			return fmt.Errorf("no server called %s", name)
		}
		s.Hub = ""
		if direct {
			s.Hub = HubDirect
		}
		return nil
	})
}

// hubServerFor is the entry agent t is given for the hub, at the address
// the agent reaches the gateway at, with a key when it reaches it from
// another machine (a WSL distro under NAT, a computer on the LAN).
func (l *Library) hubServerFor(t *Target) *Server {
	base := strings.TrimRight(gatewayOf(t), "/")
	id := hubID(t) // twins share one (twins.go)
	s := &Server{Name: HubEntry, Transport: "http", URL: base + gateway.HubMCPPath + url.PathEscape(id)}
	if hubBridged(t, base) {
		// the same router through `magpie mcp hub`, which sends the key
		// itself (browsermcp's bridge)
		s = &Server{Name: HubEntry, Transport: "stdio", Command: magpieCommand, Args: []string{"mcp", "hub", id}}
		selfCommand(s)
		if base != strings.TrimRight(gateway.URL(), "/") {
			// an agent given a gateway of its own (agent.Agent.Gateway):
			// that one, where its address would have gone
			if s.Env == nil {
				s.Env = map[string]string{}
			}
			s.Env["MAGPIE_GATEWAY"] = base
		}
	} else if k := agent.KeyAt(base); k != gateway.Token {
		s.Headers = map[string]string{"Authorization": "Bearer " + k}
	}
	if t.MCP != nil && t.MCP.Format == fmtPIDesktop && loopbackBase(base) {
		// PI-Desktop's MCP client is Electron's net.fetch, which sends
		// Chromium's Mozilla/ agent and Sec-Fetch-Site: none: the hub
		// key tells it apart from a web page (gateway.HubKey). It counts
		// only from this computer, so it goes only to a loopback address,
		// beside the local key while one is asked here (a key says who
		// may call, not that it isn't a page)
		if hk := gateway.HubKey(); hk != "" {
			if s.Headers == nil {
				s.Headers = map[string]string{}
			}
			s.Headers[gateway.HubKeyHeader] = hk
		}
	}
	ss := l.hubServers(id)
	s.CallTimeout = hubEntryCall(ss)
	// the hub's tools/list waits up to gateway.HubListWait for servers
	// still starting, which agents' own bounds for the start are under:
	// PI-Desktop gives tools/list 10s and Codex 30s, and either marks the
	// whole hub failed when a server takes longer on the first list after
	// magpie starts (connor_yang on Discord: PI-Desktop's magpie "failed"
	// often). Agents with a key for it are given one past the hub's wait
	s.StartupTimeout = hubEntryStart()
	if t.MCP != nil {
		if k, ok := t.MCP.callKey(); ok && k.start && s.CallTimeout == 0 {
			// one key for the start and a call: past the call's wait too
			s.CallTimeout = hubEntryOne()
		}
	}
	// Pi connects to a server it doesn't wait for (the hub's, reached by
	// codemode) while the first prompt is already written, so only a
	// description gives that prompt its line of what the hub serves
	// (extensions/mcp, serverSummary): told the router's instructions
	// alone, a Pi asked about a repository never saw DeepWiki (11-01)
	if t.MCP != nil && t.MCP.Format == fmtPiNative {
		s.about = gateway.HubLine(hubAbouts(ss))
		for _, a := range ss {
			for _, n := range shownDirect(a) {
				s.direct = append(s.direct, gateway.HubToolName(a.Name, n))
			}
		}
	}
	return s
}

// hubBridged says whether t is given the router as a command, `magpie mcp
// hub <id>` by the path that stays put across updates (selfCommand), in
// place of its address: Codex on this computer while the proxy settings
// it reads catch 127.0.0.1 (agent.CodexProxyCatches). Its MCP client
// sends a server's requests for 127.0.0.1 through HTTP_PROXY or
// ALL_PROXY unless NO_PROXY names that address, and a proxy that doesn't
// pass loopback on answers 502 with no body: "unexpected server
// response: HTTP 502: , when send initialize request" (bxgz233 on X, the
// ChatGPT app's Codex with all_proxy=socks5://… in the login shell). The
// command reaches the gateway directly. With no such proxy the entry is
// the address, and turns back into it once the proxy goes
// (keepHubBridged).
func hubBridged(t *Target, base string) bool {
	return t != nil && t.MCP != nil && t.MCP.Format == fmtCodex && !t.MCP.WSL && t.Agent != nil && t.Agent.WSL == "" &&
		loopbackBase(base) && codexProxied(t.MCP.Path, base)
}

// codexProxied is agent.CodexProxyCatches; a var for tests.
var codexProxied = agent.CodexProxyCatches

// hubShaped says whether e, an entry of Codex's or Claude Code's, is the
// router's as magpie writes it: its address (gateway.HubMCPPath), or a
// magpie program serving it (`magpie mcp hub`). Anything else under the
// router's name is the user's own, and is left as they wrote it.
func hubShaped(e map[string]any) bool {
	if u, _ := e["url"].(string); strings.Contains(u, gateway.HubMCPPath) {
		return true
	}
	c, _ := e["command"].(string)
	var args []string
	switch a := e["args"].(type) {
	case []string:
		args = a
	case []any:
		for _, x := range a {
			v, _ := x.(string)
			args = append(args, v)
		}
	}
	return c != "" && magpieBinary(c) && len(args) == 3 && args[0] == "mcp" && args[1] == "hub" && args[2] != ""
}

// hubForms are, by the Codex config file, the target the last sync gave
// the router to and whether it was given it as the command
// (hubBridged): keepHubBridged syncs again once that changes.
var hubForms = struct {
	sync.Mutex
	m map[string]hubForm
}{m: map[string]hubForm{}}

type hubForm struct {
	t       *Target
	base    string
	bridged bool
}

// keepHubBridged syncs again when a Codex the router was given to now
// takes the other form of its entry: a proxy set in the login shell, or
// one taken out, since the last sync (proc.LoginEnv is read again each
// minute, the system's proxy each 15 seconds).
func keepHubBridged() {
	hubForms.Lock()
	var changed []string
	for path, f := range hubForms.m {
		if hubBridged(f.t, f.base) != f.bridged {
			changed = append(changed, path)
			delete(hubForms.m, path)
		}
	}
	hubForms.Unlock()
	if len(changed) > 0 {
		resync("Codex's proxy changed (" + strings.Join(changed, ", ") + ")")
	}
}

// loopbackBase: base is an http(s) address on this computer's loopback.
func loopbackBase(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	h := u.Hostname()
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// hubCallMargin is how much longer than the longest call timeout among
// the hub's servers an agent is given for a call of the hub: the hub ends
// the call at the server's own, and the agent is told which server didn't
// answer rather than reaching its own timeout first.
const hubCallMargin = 10

// hubEntryCall is the tool timeout of the hub's entry for an agent given
// ss through it: the longest call timeout among them and hubCallMargin.
// 0 when none is longer than the hub's own wait (gateway.HubCallWait),
// which the agent's own timeout is over already: a shorter one would cut
// the others' calls.
func hubEntryCall(ss []*Server) int {
	most := 0
	for _, s := range ss {
		most = max(most, s.callSecs())
	}
	if time.Duration(most)*time.Second <= gateway.HubCallWait() {
		return 0
	}
	return most + hubCallMargin
}

// hubEntryStart is the startup timeout of the hub's entry, in seconds:
// the hub's tools/list wait and hubCallMargin, so the agent is given the
// tools the hub lists by then rather than reaching its own bound first.
// It goes to the agents with a startup key of their own (startupKey).
func hubEntryStart() int {
	return int(gateway.HubListWait()/time.Second) + hubCallMargin
}

// hubEntryOne is the timeout of the hub's entry for an agent whose one
// key bounds the start and a call alike (callKey.start): past both the
// hub's tools/list wait and its call wait.
func hubEntryOne() int {
	return int(max(gateway.HubListWait(), gateway.HubCallWait())/time.Second) + hubCallMargin
}

// HubLink is the link that adds the hub to app, at this computer's
// gateway (HubMCPAll, which needs no key here unless one is asked of this
// computer's apps too), through the install link its vendor documents:
// Cursor's cursor://anysphere.cursor-deeplink/mcp/install (docs.cursor.com,
// "MCP install links") and VS Code's vscode:mcp/install
// (code.visualstudio.com, "Add an MCP server": URL handler). Each app asks
// its user before it adds the server.
func HubLink(app string) (string, error) {
	u := strings.TrimRight(gateway.URL(), "/") + gateway.HubMCPAll
	// with the key, while one is asked of this computer's apps too
	// (gateway.KeyHere): both links take the server's headers
	keyed := func(cfg map[string]any) map[string]any {
		if k := agent.KeyAt(gateway.URL()); k != gateway.Token {
			cfg["headers"] = map[string]string{"Authorization": "Bearer " + k}
		}
		return cfg
	}
	switch app {
	case "cursor":
		cfg, _ := json.Marshal(keyed(map[string]any{"url": u}))
		return "cursor://anysphere.cursor-deeplink/mcp/install?name=" + HubEntry + "&config=" + base64.StdEncoding.EncodeToString(cfg), nil
	case "vscode":
		cfg, _ := json.Marshal(keyed(map[string]any{"name": HubEntry, "type": "http", "url": u}))
		return "vscode:mcp/install?" + url.QueryEscape(string(cfg)), nil
	}
	return "", fmt.Errorf("magpie has no install link for %q", app)
}

// Why an agent with the hub on keeps each server's own entry (AgentView's
// HubWhy).
const (
	hubNoRemote   = "no-remote"  // it keeps its servers' own entries (Claude Desktop)
	hubTaken      = "taken"      // a library server is called magpie
	hubOwn        = "own"        // the agent has an entry called magpie of its own
	hubUnreadable = "unreadable" // its MCP file could not be read
	hubCommands   = "commands"   // it runs only servers it starts as a command (Claude Science)
)

// hubFor is the hub's entry for t, or nil and why it isn't given one: the
// hub is off, the agent has none of the hub's servers, or it can't take
// the entry (why).
func (l *Library) hubFor(t *Target, a *Applied, entries map[string]map[string]any) (*Server, string) {
	if !l.MCPHub || t.MCP == nil {
		return nil, ""
	}
	id := t.Agent.ID
	if !slices.ContainsFunc(l.MCP, func(s *Server) bool { return slices.Contains(s.Agents, id) && inHub(s, id) }) {
		return nil, ""
	}
	hs := l.hubServerFor(t)
	if why := l.hubWhy(t, a, entries, hs); why != "" {
		return nil, why
	}
	return hs, ""
}

// hubWhy is why t can't take the router's entry hs, "" when it can,
// whether or not any server is ticked for it yet: reachNow asks it before
// Turn all on gives an agent its first server.
func (l *Library) hubWhy(t *Target, a *Applied, entries map[string]map[string]any, hs *Server) string {
	// Claude Science keeps a remote server in its own database
	// (science.go): every server is its own entry
	if t.MCP.Format == fmtScience {
		return hubCommands
	}
	// Claude Desktop takes a remote server only in magpie's profile,
	// which goes when it leaves magpie's gateway: the servers it runs
	// stay in its own file, each in its own entry
	if err := t.MCP.supports(hs); err != nil || !t.MCP.takes(hs) {
		return hubNoRemote
	}
	if l.server(HubEntry) != nil {
		return hubTaken
	}
	if _, ok := entries[HubEntry]; ok && !slices.Contains(a.MCP, HubEntry) && !l.sharerWrote(t, HubEntry) {
		return hubOwn
	}
	if err := t.MCP.foreign(entries[HubEntry]); err != nil {
		return hubOwn
	}
	return ""
}

// sharerWrote is whether another agent reading the very file t does has
// name down as written by magpie: Antigravity and agy share
// ~/.gemini/config/mcp_config.json, and the entry the one wrote there is
// magpie's for the other too, not a server of the user's own
// (izhidigua on X).
func (l *Library) sharerWrote(t *Target, name string) bool {
	id := t.Agent.ID
	for other, a := range l.Applied {
		if other == id || a == nil || !slices.Contains(a.MCP, name) {
			continue
		}
		if o := targetByID(other); o != nil && o.MCP != nil && o.MCP.Path == t.MCP.Path {
			return true
		}
	}
	return false
}

// ---- what the gateway asks -------------------------------------------------

type theHub struct{}

func (theHub) On() bool { return hubOn() }

// hubServers are the servers the hub gives agent, by name: for "" (the
// address any other app is given), every server in the library.
func hubServers(agentID string) []*Server {
	l, err := load()
	if err != nil || !l.MCPHub {
		return nil
	}
	return l.hubServers(agentID)
}

// hubServers are the servers the hub gives agentID from l, by name. An
// id with a project's key after it (gateway.HubProjectSep, projectHubs)
// is the agent in that project: the global set with the project's own
// servers added and those it turns off left out.
func (l *Library) hubServers(agentID string) []*Server {
	out, _ := l.givenTo(agentID)
	return out
}

// givenTo are the servers agentID is given from l: through the hub
// (hubServers), and each one's own entry while the hub is on (direct,
// none for the hub's own address, which no agent is).
func (l *Library) givenTo(agentID string) (hub, direct []*Server) {
	id, key, scoped := strings.Cut(agentID, gateway.HubProjectSep)
	var p *Project
	var given map[string][]string // the project's servers, its plugins' too
	if scoped {
		p = l.projectByKey(key)
	}
	if p != nil {
		_, given, _ = l.withPlugins(p)
	}
	natives := l.claudeHubNatives(id, p)
	for _, s := range l.MCP {
		on := id == "" && !s.Hidden || slices.Contains(s.Agents, id)
		if p != nil {
			if slices.Contains(p.ServersOff[s.Name], id) {
				on = false
			} else if !s.Hidden && slices.Contains(given[s.Name], id) {
				on = true
			}
		}
		if _, ok := natives[s.Bundle]; ok && s.Bundle != "" {
			on = false // Claude Code runs the plugin's own
		}
		if on && inHub(s, id) {
			hub = append(hub, s)
		} else if on && id != "" && !s.Hidden {
			direct = append(direct, s)
		}
	}
	sort.SliceStable(hub, func(i, j int) bool { return hub[i].Name < hub[j].Name })
	return hub, direct
}

// hubGiven are the servers the hub gives agentID (hubServers) and those
// the agent is given directly beside it (givenTo).
func hubGiven(agentID string) (hub, direct []*Server) {
	l, err := load()
	if err != nil || !l.MCPHub {
		return nil, nil
	}
	return l.givenTo(agentID)
}

func (theHub) Servers(agentID string) []gateway.HubServer {
	ss, direct := hubGiven(agentID)
	out := hubAbouts(ss)
	// a Remote magpie's router is told of without the tools the agent has
	// from this Library's own servers (twinTools): its instructions name
	// only what it adds
	own := ownPrefixes(ss, nil, direct)
	dead := map[string]bool{}
	if slices.ContainsFunc(ss, func(s *Server) bool { return s.Bridge != "" }) {
		for i, s := range ss {
			out[i].Tools = slices.DeleteFunc(out[i].Tools, func(t gateway.HubToolNote) bool { return deadOwn(s, t.Name, dead) })
		}
	}
	for i := range out {
		if out[i].Bridge && len(own) > 0 {
			out[i].Tools = slices.DeleteFunc(out[i].Tools, func(t gateway.HubToolNote) bool { return twinTool(t.Name, own) && !dead[t.Name] })
		}
	}
	return out
}

// hubAbouts are ss as an agent is told of them.
func hubAbouts(ss []*Server) []gateway.HubServer {
	out := make([]gateway.HubServer, len(ss))
	for i, s := range ss {
		out[i] = hubServerOf(s)
	}
	return out
}

// hereOnly is whether s acts as this computer's user beyond what its
// tools' arguments say (gateway.HubServer's HereOnly): Magpie Browser and
// another magpie's router (keepsSession), and magpie's image, memory,
// sessions, settings and mailbox servers.
func hereOnly(s *Server) bool {
	return keepsSession(s) || isSelf(s) || isMemory(s) || isSessions(s) || isSettings(s) || isMailbox(s)
}

// isMailbox is whether s is magpie's own mailbox server (`magpie mcp
// mailbox`), where this computer's agents write to each other.
func isMailbox(s *Server) bool {
	return !s.Remote() && len(s.Args) >= 2 && s.Args[0] == "mcp" && s.Args[1] == "mailbox"
}

// isSettings is whether s is magpie's own settings server (`magpie mcp
// settings`), which reads how this computer's magpie is set up and changes
// it.
func isSettings(s *Server) bool {
	return !s.Remote() && len(s.Args) >= 2 && s.Args[0] == "mcp" && s.Args[1] == "settings"
}

// isSessions is whether s is magpie's own sessions server (`magpie mcp
// sessions`), which reads this computer's user's conversations.
func isSessions(s *Server) bool {
	return !s.Remote() && len(s.Args) >= 2 && s.Args[0] == "mcp" && s.Args[1] == "sessions"
}

// isMemory is whether s is magpie's own memory server (`magpie mcp
// memory`), which holds what is known about this computer's user.
func isMemory(s *Server) bool {
	return !s.Remote() && len(s.Args) >= 2 && s.Args[0] == "mcp" && s.Args[1] == "memory"
}

// openToSent is whether a run a comment on a page started may call s: of
// magpie's own servers the artifacts and web search alone, as at the
// gateway's own routes (gateway.SentClosed), run by a command or reached by
// a URL, and no other magpie's router, which has them all. A server the
// user added is the agent's own rules'.
func openToSent(s *Server) bool {
	if s.Remote() {
		u, err := url.Parse(s.URL)
		return s.Bridge == "" && (err != nil || !strings.HasPrefix(u.Path, ownMCPPaths) || u.Path == gateway.SearchMCPPath)
	}
	if !ownServer(s) && !strings.HasPrefix(serverKey(s), "magpie mcp ") {
		return true
	}
	return len(s.Args) > 1 && (s.Args[1] == "artifacts" || s.Args[1] == "search")
}

// ownMCPPaths begins every route of magpie's own MCP servers.
const ownMCPPaths = "/mcp/magpie/"

// ownRoute is the gateway's own route that serves what s, one of magpie's
// own servers that passes each call on to it, does (HubServer's Own): ""
// for any other server. It is known by its arguments, as isSelf knows it.
func ownRoute(s *Server) string {
	if s.Plugin != "" || s.Remote() || len(s.Args) < 2 || s.Args[0] != "mcp" {
		return ""
	}
	switch s.Args[1] {
	case "image":
		return gateway.ImageMCPPath
	case "vision":
		return gateway.VisionMCPPath
	case "search":
		return gateway.SearchMCPPath
	}
	return ""
}

// readsVideo is whether tool on s is magpie's own read_video, whether s
// is the program that passes calls on to the gateway's route or is given
// as that route's address.
func readsVideo(s *Server, tool string) bool {
	route := ownRoute(s)
	if s.Remote() {
		if u, err := url.Parse(s.URL); err == nil {
			route = strings.TrimRight(u.Path, "/")
		}
	}
	return gateway.IsReadVideo(route, tool)
}

// wantsCaller is whether a call of tool on s is made with the calling
// agent's roots and name (imageMeta): magpie's image and memory servers,
// and Magpie Artifacts' publish, which keeps who published a version and
// the folder it worked in, so a comment on the page goes back to that
// agent's session. The router runs `magpie mcp artifacts` once, in
// magpie's own folder, so its bridge names neither (czr on Discord: a
// page Pi published through the router was sent to Claude Code, in the
// user's home). Its read, data and check tools read and write files in
// the agent's folder (file_path, out_dir), never in magpie's. Its others
// touch no folder and keep no agent.
// Magpie Mailbox's post keeps the agent that posted and its folder, as
// publish does; reading keeps nothing.
func wantsCaller(s *Server, tool string) bool {
	return isSelf(s) || isMemory(s) || (serverKey(s) == artifactsKey && slices.Contains(artifactsInFolder, tool)) || (isMailbox(s) && tool == "post")
}

// visitorServers are ss without those the hub's caller of ctx isn't
// given (gateway.HubVisitor): the gateway leaves them out too, and this
// holds when it doesn't.
func visitorServers(ctx context.Context, ss []*Server) []*Server {
	v := gateway.HubVisitorOf(ctx)
	// one given at the gateway's own route instead (HubVisitor.Twin) isn't
	// run here for it: the gateway lists and calls that route itself
	return slices.DeleteFunc(ss, func(s *Server) bool { return !v.Runs(hubServerOf(s)) })
}

func (theHub) Tools(ctx context.Context, agentID string) []gateway.HubTool {
	ss, direct := hubGiven(agentID)
	ss = visitorServers(ctx, ss)
	if gateway.FromRouter(ctx) {
		// another magpie's router: not given a Remote magpie's back
		ss = slices.DeleteFunc(ss, func(s *Server) bool { return s.Bridge != "" })
	}
	lists := make([][]gateway.HubTool, len(ss))
	listed := make([]bool, len(ss))
	var wg sync.WaitGroup
	for i, s := range ss {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var ts []map[string]json.RawMessage
			var says serverSays
			var err error
			if s.Plugin != "" {
				ts, err = pluginHubTools(ctx, s)
			} else {
				b := backendOf(s)
				ts, err = b.tools(ctx)
				says = b.said()
			}
			if err != nil {
				return
			}
			listed[i] = true
			noteCard(s, says, ts)
			d := toolDefaultsOf(s)
			for _, t := range ts {
				var name string
				if json.Unmarshal(t["name"], &name) != nil || name == "" || slices.Contains(s.DisabledTools, name) {
					continue
				}
				if readsVideo(s, name) && gateway.HubVideoRefusal(ctx) != "" {
					continue
				}
				t = d.Relax(name, t)
				if slices.Contains(s.ShownTools, name) {
					t = gateway.HubAlwaysLoad(t)
				}
				lists[i] = append(lists[i], gateway.HubTool{Server: s.Name, Tool: name, Spec: t, Roots: wantsCaller(s, name), Client: wantsClient(s), Wait: s.callWait()})
			}
		}()
	}
	wg.Wait()
	own := ownPrefixes(ss, listed, direct)
	// one of magpie's own tools that can only say how to set it up gives
	// way to a Remote magpie's router that listed beside it (deadOwn)
	dead := map[string]bool{}
	if slices.ContainsFunc(ss, func(s *Server) bool { return s.Bridge != "" && listed[slices.Index(ss, s)] }) {
		for i, s := range ss {
			lists[i] = slices.DeleteFunc(lists[i], func(t gateway.HubTool) bool { return deadOwn(s, t.Tool, dead) })
		}
	}
	var out []gateway.HubTool
	for i, l := range lists {
		if ss[i].Bridge != "" && len(own) > 0 {
			l = slices.DeleteFunc(l, func(t gateway.HubTool) bool { return twinTool(t.Tool, own) && !dead[t.Tool] })
		}
		out = append(out, l...)
	}
	return out
}

func (theHub) Call(ctx context.Context, agentID, server, tool string, args json.RawMessage) (json.RawMessage, error) {
	ss := hubServers(agentID)
	i := slices.IndexFunc(ss, func(s *Server) bool { return s.Name == server })
	if i >= 0 && !gateway.HubVisitorOf(ctx).Runs(hubServerOf(ss[i])) {
		return nil, errors.New("it isn't given to this caller. " + gateway.HubHeldReason(hubServerOf(ss[i])))
	}
	if i < 0 && agentID == "" {
		return nil, errors.New("it isn't in magpie's Library")
	}
	if i < 0 {
		return nil, fmt.Errorf("it isn't switched on for %s in magpie's Library", gateway.HubAgentOf(agentID))
	}
	s := ss[i]
	if s.Bridge != "" && gateway.FromRouter(ctx) {
		return nil, errors.New("it is another magpie's router, which isn't run for a magpie's router")
	}
	if slices.Contains(s.DisabledTools, tool) {
		return nil, errors.New("the tool is turned off in magpie's Library")
	}
	if gateway.HubCallerOf(ctx).Sent != "" && !openToSent(s) {
		return nil, errors.New(gateway.SentClosed)
	}
	// the router asks the gateway for it as this computer's own, so who
	// asked is judged here, where every way to the router's tools passes
	if readsVideo(s, tool) {
		if why := gateway.HubVideoRefusal(ctx); why != "" {
			return nil, errors.New(why)
		}
	}
	var meta map[string]any
	if wantsCaller(s, tool) {
		meta = imageMeta(gateway.HubCallerOf(ctx))
	}
	if c := gateway.HubCallerOf(ctx); c.Base != "" && serverKey(s) == artifactsKey {
		// an agent on another computer is given links at the address it
		// reaches magpie at, not this computer's 127.0.0.1 (#7890)
		if meta == nil {
			meta = map[string]any{}
		}
		meta[gateway.HubBaseMeta] = c.Base
	}
	if c := gateway.HubCallerOf(ctx); c.Sent != "" && serverKey(s) == artifactsKey {
		// the call comes to the gateway again from magpie's own process:
		// that it is a run's that a comment started goes with it (#12166)
		if meta == nil {
			meta = map[string]any{}
		}
		meta[gateway.HubSentMeta] = c.Sent
	}
	if c := gateway.HubCallerOf(ctx); c.Session != "" && keepsSession(s) {
		if meta == nil {
			meta = map[string]any{}
		}
		meta[gateway.HubSessionMeta] = c.Session
	}
	// Forward _meta["magpie/client"] only (never workspace roots) across
	// /mcp/magpie/hub bridges and to custom servers with PassClient opted in (#10906).
	if c := gateway.HubCallerOf(ctx); c.Client != "" && wantsClient(s) {
		if meta == nil {
			meta = map[string]any{}
		}
		if _, set := meta[gateway.HubClientMeta]; !set {
			meta[gateway.HubClientMeta] = c.Client
		}
	}
	// a header its server takes an argument in too is made from args after
	if v := gateway.HubVisitorOf(ctx); v.Key != "" && isMemory(s) {
		if meta == nil {
			meta = map[string]any{}
		}
		meta[gateway.HubKeyMeta] = v.Key
	}
	args, _ = toolDefaultsOf(s).Fill(ctx, tool, args)
	if s.Plugin != "" {
		return pluginHubCall(ctx, gateway.HubAgentOf(agentID), s, tool, args)
	}
	return backendOf(s).call(ctx, tool, args, meta)
}

// Request forwards an MCP resources/* or prompts/* JSON-RPC request to server
// through the same Library server pool and access checks as Call.
func (theHub) Request(ctx context.Context, agentID, server, method string, params json.RawMessage) (json.RawMessage, error) {
	switch method {
	case "resources/list", "resources/read", "prompts/list", "prompts/get":
	default:
		return nil, fmt.Errorf("unsupported MCP primitive method %q", method)
	}
	ss := hubServers(agentID)
	i := slices.IndexFunc(ss, func(s *Server) bool { return s.Name == server })
	if i >= 0 && !gateway.HubVisitorOf(ctx).Runs(hubServerOf(ss[i])) {
		return nil, errors.New("it isn't given to this caller. " + gateway.HubHeldReason(hubServerOf(ss[i])))
	}
	if i < 0 {
		return nil, errors.New("it isn't in magpie's Library")
	}
	s := ss[i]
	if s.Bridge != "" && gateway.FromRouter(ctx) {
		return nil, errors.New("it is another magpie's router, which isn't run for a magpie's router")
	}
	c, err := backendOf(s).connect(ctx)
	if err != nil {
		return nil, err
	}
	var pObj any
	if len(params) > 0 && string(params) != "null" {
		if uerr := json.Unmarshal(params, &pObj); uerr != nil {
			return nil, fmt.Errorf("invalid params: %w", uerr)
		}
	}
	m, err := c.ask(ctx, method, pObj)
	if err != nil {
		return nil, err
	}
	if m.Error != nil {
		return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
	}
	if len(m.Result) == 0 {
		return json.RawMessage(`{}`), nil
	}
	return m.Result, nil
}

// isHubBridge is whether s points at another magpie's MCP router
// (/mcp/magpie/hub...).
func isHubBridge(s *Server) bool {
	if !s.Remote() {
		return false
	}
	u, err := url.Parse(s.URL)
	return err == nil && strings.HasPrefix(u.Path, gateway.HubMCPAll)
}

// wantsClient is whether s receives _meta["magpie/client"] (without
// workspace roots): another magpie's MCP router bridge, or a custom server
// that opted in with PassClient (#10906).
func wantsClient(s *Server) bool {
	return isHubBridge(s) || s.PassClient
}

// keepsSession is whether s is told which of the hub's callers a call is
// from: Magpie Browser, which works in a tab of each caller's own (one
// process serves every agent behind the hub, so its own session would be
// all of theirs), and another magpie's router, which passes it on to its
// Magpie Browser. No other server is sent it.
func keepsSession(s *Server) bool {
	if s.Remote() {
		return isHubBridge(s)
	}
	return len(s.Args) >= 2 && s.Args[0] == "mcp" && s.Args[1] == "browser"
}

// imageMeta is the _meta a call of magpie's image or memory server, or
// Magpie Artifacts' publish, is made with:
// the calling agent's roots, which it saves into, and its name, which its
// requests go under.
func imageMeta(c gateway.HubCaller) map[string]any {
	m := map[string]any{gateway.HubRootsMeta: append([]string{}, c.Roots...)}
	if c.Client != "" {
		m[gateway.HubClientMeta] = c.Client
	}
	return m
}

func (theHub) Stop() { hubStopAll() }

func (theHub) Prune() { hubPrune() }

// hubPrune ends each server the hub holds that the library no longer
// gives as it was started: the hub off, the server gone or edited. One
// ticked for no agent is still given to other apps (HubMCPAll), and ends
// when idle. A library that can't be read ends nothing.
func hubPrune() {
	hubPool.Lock()
	held := len(hubPool.m)
	hubPool.Unlock()
	if held == 0 {
		return
	}
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return
	}
	given := map[string]string{}
	if l.MCPHub {
		for _, s := range l.MCP {
			if inHub(s, "") {
				given[s.Name] = hubKey(s)
			}
		}
	}
	var gone []*backend
	hubPool.Lock()
	for name, b := range hubPool.m {
		if k, ok := given[name]; !ok || k != b.key {
			gone = append(gone, b)
			delete(hubPool.m, name)
		}
	}
	hubPool.Unlock()
	for _, b := range gone {
		b.stop()
	}
}

// ---- the servers it runs -----------------------------------------------------

// hubPool is each server the hub uses, by name.
var hubPool = struct {
	sync.Mutex
	m map[string]*backend
}{m: map[string]*backend{}}

// hubKey is the server as it is run: an edit, or a sign-in since, is
// another to start.
func hubKey(s *Server) string {
	// with the opt-outs it is started with: turning them off starts it again
	c := *noTrack(s.live())
	c.Agents, c.DisabledTools, c.ShownTools, c.ToolDefaults, c.Accounts, c.Account = nil, nil, nil, nil, nil, ""
	b, _ := json.Marshal(c)
	// the sign-in in use too: another account is another to start
	in := s.Transport == "http" && mcpauth.SignedIn(s.Name, s.URL)
	return fmt.Sprintf("%s|%v|%s", b, in, map[bool]string{true: mcpauth.InUse(s.Name)}[in])
}

func backendOf(s *Server) *backend {
	key := hubKey(s)
	hubPool.Lock()
	defer hubPool.Unlock()
	b := hubPool.m[s.Name]
	if b != nil && b.key != key {
		go b.stop()
		b = nil
	}
	if b == nil {
		c := *s
		b = &backend{s: &c, key: key, router: isRouter(&c)}
		hubPool.m[s.Name] = b
	}
	return b
}

// hubStopAll ends every server the hub started, and waits for them.
func hubStopAll() {
	hubPool.Lock()
	all := hubPool.m
	hubPool.m = map[string]*backend{}
	hubPool.Unlock()
	var wg sync.WaitGroup
	for _, b := range all {
		wg.Add(1)
		go func() { defer wg.Done(); b.stop() }()
	}
	wg.Wait()
}

// hubConn is a connection to a server the hub holds.
type hubConn interface {
	ask(ctx context.Context, method string, params any) (*rpcMsg, error)
	alive() bool
	close()
	// said is what the server said of itself in initialize's result
	said() serverSays
}

// backend is one server the hub uses: its connection while it has one,
// and the tools it last listed.
type backend struct {
	s   *Server
	key string

	mu      sync.Mutex
	conn    hubConn
	ready   chan struct{} // while it is being connected to
	err     error         // why the last connection failed
	list    []map[string]json.RawMessage
	listed  bool
	at      time.Time  // when list was listed
	says    serverSays // what the server said of itself when it was connected to
	busy    int
	idle    *time.Timer
	stopped bool
	// router: the server is another magpie's router, whose event stream
	// says when its tools change (watch); watching, it is open now
	router, watching bool
	// changes is how often the server said its tools changed, and hearing,
	// a goroutine is asking for them (hear)
	changes int
	hearing bool
	// listing is closed when the list being asked for now is in (tools):
	// every other list waits for it, not asking the server again; gaveUp,
	// it ended with its caller, not with the server's answer
	listing chan struct{}
	listErr error
	gaveUp  bool
}

var errHubStopped = errors.New("magpie stopped it")

var errRouterListing = errors.New("its tools are being listed")

// connect is the connection to the server, made when there is none: a
// command started, a URL initialized. A start goes on when ctx ends, for
// the next to use.
func (b *backend) connect(ctx context.Context) (hubConn, error) {
	b.mu.Lock()
	if b.stopped {
		b.mu.Unlock()
		return nil, errHubStopped
	}
	if b.conn != nil && !b.conn.alive() {
		go b.conn.close()
		b.conn = nil
	}
	if b.conn != nil {
		c := b.conn
		b.mu.Unlock()
		return c, nil
	}
	if b.ready == nil {
		b.ready = make(chan struct{})
		go b.start(b.ready)
	}
	ready := b.ready
	b.mu.Unlock()
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn != nil {
		return b.conn, nil
	}
	if b.err == nil {
		return nil, errHubStopped
	}
	return nil, b.err
}

func (b *backend) start(ready chan struct{}) {
	each := remoteStep
	if b.s.Transport == "stdio" {
		each = stdioStep
	}
	ctx, cancel := context.WithTimeout(context.Background(), each)
	defer cancel()
	c, err := dialHub(ctx, b.s, b.changed)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped && c != nil {
		go c.close()
		c = nil
	}
	b.conn, b.err, b.ready = c, err, nil
	if c != nil {
		b.says = c.said()
		// it works now: the Library's "connection refused" from before
		// is checked again, not shown on (李飞 on Discord)
		forgetFailed(b.s.Name)
	}
	if h, ok := c.(*httpConn); ok && b.router {
		go b.watch(h)
	}
	close(ready)
}

// said is what the server said of itself when it was last connected to.
func (b *backend) said() serverSays {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.says
}

// use and done count the calls using the server; it is ended hubIdle after
// the last, or the server's own idle timeout, and never with KeepAlive
// (Server.idleFor).
func (b *backend) use() {
	b.mu.Lock()
	b.busy++
	if b.idle != nil {
		b.idle.Stop()
		b.idle = nil
	}
	b.mu.Unlock()
}

func (b *backend) done() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.busy--
	if b.busy > 0 || b.stopped {
		return
	}
	d := b.s.idleFor(hubIdle)
	if b.watching && b.s.IdleTimeout == 0 {
		// another magpie's router, held to hear of its tools changing
		// (watch): a session and a quiet stream are no load to keep
		d = 0
	}
	if d <= 0 {
		return
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		b.mu.Lock()
		if b.idle != t || b.busy > 0 || b.conn == nil {
			b.mu.Unlock()
			return
		}
		c := b.conn
		b.conn, b.idle = nil, nil
		b.mu.Unlock()
		c.close()
	})
	b.idle = t
}

// stop ends the server for good: it was edited, the hub turned off, or
// magpie is stopping.
func (b *backend) stop() {
	b.mu.Lock()
	b.stopped = true
	if b.idle != nil {
		b.idle.Stop()
		b.idle = nil
	}
	c := b.conn
	b.conn = nil
	b.mu.Unlock()
	if c != nil {
		c.close()
	}
}

// tools are the tools the server lists, every page of them. One list is
// asked for at a time, whoever wants it: a server that reaches this
// router again (an older magpie's router, or a command such as
// mcp-remote at this magpie's /mcp/magpie/hub, which can't say which
// routers it came through) asked for its list while its own was being
// asked for, and each list asked again, without end (JiasongShao on X).
// Now that one waits for the list in hand, and ends with its caller, or
// is given none at once when a router asks for a router's (an address
// under /mcp/magpie/hub, which is how such a loop is met).
func (b *backend) tools(ctx context.Context) ([]map[string]json.RawMessage, error) {
	b.use()
	defer b.done()
	for {
		b.mu.Lock()
		if b.listed && !b.unwatched() {
			ts := b.list
			b.mu.Unlock()
			return ts, nil
		}
		if wait := b.listing; wait != nil {
			if b.router && gateway.FromRouter(ctx) {
				// a router asks for a router's list while one is being
				// asked for: it may be that one's own, come round through
				// an older magpie, which says only that a router asks.
				// Given none, at once: held, it would wait for itself
				// until its caller went; given the last list, each list
				// would hold the one before and grow without end
				b.mu.Unlock()
				return nil, errRouterListing
			}
			if b.router && b.list != nil {
				// another magpie's router being asked again: its last
				// list meanwhile
				ts := b.list
				b.mu.Unlock()
				return ts, nil
			}
			b.mu.Unlock()
			select {
			case <-wait:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			b.mu.Lock()
			listed, ts, err, gaveUp := b.listed, b.list, b.listErr, b.gaveUp
			b.mu.Unlock()
			switch {
			case listed:
				return ts, nil
			case gaveUp && ctx.Err() == nil:
				// its caller went: asked again for this one
				continue
			case gaveUp:
				return nil, ctx.Err()
			}
			return nil, err
		}
		done := make(chan struct{})
		b.listing = done
		b.mu.Unlock()
		all, err := b.listAll(ctx)
		b.mu.Lock()
		b.listing, b.listErr, b.gaveUp = nil, err, err != nil && ctx.Err() != nil
		close(done)
		if err != nil {
			defer b.mu.Unlock()
			if b.router && b.list != nil {
				// another magpie's router not answering now: its tools as
				// last listed, for this list, and asked again next time
				return b.list, nil
			}
			return nil, err
		}
		was, had := b.list, b.at
		changed := had.IsZero() || !sameTools(was, all)
		if changed {
			// the Version changes before the list is given out: a reader
			// that has the new list has its Version too (#8375)
			hubGen.Add(1)
		}
		b.list, b.listed, b.at = all, true, time.Now()
		b.mu.Unlock()
		if changed {
			gateway.HubChanged()
		}
		return all, nil
	}
}

// listAll asks the server for its tools, every page of them.
func (b *backend) listAll(ctx context.Context) ([]map[string]json.RawMessage, error) {
	c, err := b.connect(ctx)
	if err != nil {
		return nil, err
	}
	all := toolsHeld{left: toolsLeft{server: b.s.Name}}
	cursor := ""
	for page := 0; page < maxToolPages; page++ {
		var params any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		m, err := c.ask(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		if m.Error != nil {
			if m.Error.Code == -32601 || page > 0 {
				break
			}
			return nil, errors.New("tools/list: " + m.Error.Message)
		}
		tools, next, err := toolsPageOf(m.Result)
		if err != nil {
			return nil, errors.New("tools/list: " + err.Error())
		}
		if !all.add(tools) || next == "" || next == cursor {
			break
		}
		cursor = next
	}
	return all.tools, nil
}

// call runs one tool, with meta as its _meta when there is one, and is its
// result as the server gave it.
func (b *backend) call(ctx context.Context, tool string, args json.RawMessage, meta map[string]any) (json.RawMessage, error) {
	b.use()
	defer b.done()
	c, err := b.connect(ctx)
	if err != nil {
		return nil, err
	}
	note, progress := gateway.HubNoteOf(ctx)
	if ask := gateway.HubAskOf(ctx); note != nil || ask != nil {
		// the agent is told what the server says of this call
		// (mcp_hub_notes.go): asked for progress, under a token of its
		// own; and asked what the server asks during it
		n := newCallNotes(note)
		n.ctx, n.ask = ctx, ask
		if progress {
			if meta == nil {
				meta = map[string]any{}
			}
			meta["progressToken"] = n.token
		}
		ctx = withNotes(ctx, n)
	}
	params := map[string]any{"name": tool, "arguments": args}
	if meta != nil {
		params["_meta"] = meta
	}
	for round := 0; ; round++ {
		m, err := c.ask(ctx, "tools/call", params)
		if err != nil {
			return nil, err
		}
		if m.Error != nil {
			return nil, fmt.Errorf("%s (%d)", m.Error.Message, m.Error.Code)
		}
		// a server of the versions with no initialize asks for input in
		// its result, and is asked the call again, under a new id, with
		// the answers and its state (spec basic/patterns/mrtr.mdx)
		r := inputRequiredOf(m.Result)
		if r == nil {
			return asBefore(m.Result), nil
		}
		if round == maxInputRounds {
			return nil, fmt.Errorf("it asked for input %d times and didn't answer", round+1)
		}
		answers, err := r.answer(ctx)
		if err != nil {
			return nil, err
		}
		params = r.again(params, answers)
	}
}

// healthErr is a check's finding as the hub tells an agent.
func healthErr(h ServerHealth) error {
	var s string
	switch {
	case h.State == "auth":
		s = "it asks for a sign-in or a key: sign in to it, or give it its key, in magpie's Library"
	case h.Why == "notfound":
		s = "its command " + h.Detail + " wasn't found"
	case h.Why == "start":
		s = "it couldn't be started: " + h.Detail
	case h.Why == "exited":
		s = "it exited"
		if h.Code != 0 {
			s += fmt.Sprintf(" (%d)", h.Code)
		}
		if h.Detail != "" {
			s += ": " + h.Detail
		}
	case h.Why == "timeout":
		s = "it didn't answer in time"
		if h.Step != "" {
			s = "it didn't answer " + h.Step + " in time"
		}
	case h.Why == "http":
		s = "it answered " + h.Detail
	case h.Why == "refused" || h.Why == "unreachable":
		s = "it couldn't be reached: " + h.Detail
	case h.Why == "nobrowser":
		s = "it starts a Chrome, and there is none where magpie runs: use Magpie Browser, or give it " + h.Detail + " for a Chrome it can reach"
	case h.Why == "novar":
		s = h.Detail + " isn't set where magpie runs"
	case h.Why == "version":
		s = "it speaks only MCP " + h.Detail + ", which magpie doesn't speak yet: make it direct in magpie's Library (magpie library mcp router <name> direct), so each agent connects to it itself"
	default:
		s = h.Detail
	}
	return errors.New(s)
}

// dialHub connects to s, initialized, for the hub; changed is called when
// it says its tools changed.
func dialHub(ctx context.Context, s *Server, changed func()) (hubConn, error) {
	var c *streamConn
	var err error
	switch s.Transport {
	case "stdio":
		c, err = dialStdio(s, changed)
	case "sse":
		c, err = dialSSE(ctx, s, changed)
	default:
		hc, err := dialHTTP(ctx, s)
		if err != nil {
			return nil, err
		}
		return hc, nil
	}
	if err != nil {
		return nil, err
	}
	o := checkOpening("", map[string]any{"elicitation": map[string]any{}})
	if s.Transport == "stdio" {
		o.key = stdioKey(s, "")
	}
	op, h := openServer(ctx, o, func(ctx context.Context, _ int, method string, params any) (*rpcMsg, *ServerHealth) {
		if s.Transport != "stdio" && method == "server/discover" {
			// an SSE server is one of the versions before 2026-07-28: the
			// versions after have no such transport
			return nil, nil
		}
		m, err := c.ask(ctx, method, params)
		if err != nil {
			h := failed("dial", err.Error())
			return nil, &h
		}
		return m, nil
	})
	if h != nil {
		c.close()
		return nil, healthErr(*h)
	}
	if op.md != nil {
		// no session to open; the server is told what magpie is with
		// each request, and tells of its tools changing on a listen of
		// its own (spec basic/patterns/subscriptions.mdx)
		c.md = op.md
		c.says = saysOf(op.md.result)
		if l := op.md.listen("magpie-listen"); l != nil {
			_ = c.send(ctx, l)
		}
		return c, nil
	}
	if err := c.send(ctx, initializedNote); err != nil {
		c.close()
		return nil, err
	}
	c.says = saysOf(op.init.Result)
	return c, nil
}

// waiters are the requests sent on a stream (a command's stdout, an SSE
// stream) waiting for their replies, by id.
type waiters struct {
	mu   sync.Mutex
	next int
	wait map[string]chan *rpcMsg
	// notes are the waiting calls' that are told the server's
	// notifications about them (mcp_hub_notes.go)
	notes map[string]*callNotes
	gone  error
}

func (w *waiters) open(n *callNotes) (int, chan *rpcMsg, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.gone != nil {
		return 0, nil, w.gone
	}
	w.next++
	ch := make(chan *rpcMsg, 1)
	if w.wait == nil {
		w.wait = map[string]chan *rpcMsg{}
	}
	w.wait[fmt.Sprint(w.next)] = ch
	if n != nil {
		if w.notes == nil {
			w.notes = map[string]*callNotes{}
		}
		w.notes[fmt.Sprint(w.next)] = n
	}
	return w.next, ch, nil
}

func (w *waiters) drop(id int) {
	w.mu.Lock()
	delete(w.wait, fmt.Sprint(id))
	delete(w.notes, fmt.Sprint(id))
	w.mu.Unlock()
}

// progressOf is the waiting call the server was given tok for.
func (w *waiters) progressOf(tok string) *callNotes {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, n := range w.notes {
		if n.token == tok {
			return n
		}
	}
	return nil
}

// lone is the notes of the one request waiting, when only one is: a log
// line on a stream that every reply shares is that request's, and whose
// it is isn't known while two are waiting.
func (w *waiters) lone() *callNotes {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.wait) != 1 {
		return nil
	}
	for id := range w.wait {
		return w.notes[id]
	}
	return nil
}

func (w *waiters) deliver(m *rpcMsg) {
	id := string(bytes.TrimSpace(m.ID))
	w.mu.Lock()
	ch := w.wait[id]
	delete(w.wait, id)
	delete(w.notes, id)
	w.mu.Unlock()
	if ch != nil {
		ch <- m
	}
}

// end fails every request waiting, and those after: the stream ended.
func (w *waiters) end(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.gone != nil {
		return
	}
	w.gone = err
	for id, ch := range w.wait {
		close(ch)
		delete(w.wait, id)
	}
	w.notes = nil
}

func (w *waiters) err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.gone
}

// streamConn is a connection whose replies come on a stream: a command's
// stdout or an SSE stream. send writes a message to the server.
type streamConn struct {
	w       waiters
	send    func(ctx context.Context, b []byte) error
	stopped func()
	once    sync.Once
	says    serverSays
	asked   serverAsks
	// md: a command of the versions with no initialize, told what magpie
	// is with each request (mcp_modern.go)
	md *modern
}

// read takes one message off the stream: a reply is its request's, a
// request of the server's own is answered (ping; nothing else is offered),
// a note that its tools changed has them listed again, and a call's
// progress or log line goes to the call it is about (mcp_hub_notes.go).
func (c *streamConn) read(b []byte, changed func()) {
	var m rpcMsg
	if m.read(b) != nil {
		// a line that isn't JSON-RPC is a server logging to the wrong
		// stream; agents pass over it too
		return
	}
	id := bytes.TrimSpace(m.ID)
	switch {
	case m.Method != "" && len(id) > 0 && string(id) != "null":
		// on a stream every reply shares, a question is the one call's
		// waiting then
		c.asked.answer(&m, c.w.lone, c.send)
	case m.Method == "notifications/tools/list_changed":
		changed()
	case m.Method == "notifications/progress":
		c.w.progressOf(progressTokenOf(&m)).take(&m)
	case m.Method == "notifications/message":
		c.w.lone().take(&m)
	case m.Method == "":
		c.w.deliver(&m)
	}
}

func (c *streamConn) ask(ctx context.Context, method string, params any) (*rpcMsg, error) {
	id, ch, err := c.w.open(notesOf(ctx))
	if err != nil {
		return nil, err
	}
	defer c.w.drop(id)
	if c.md != nil {
		params = c.md.params(params)
	}
	if err := c.send(ctx, request(id, method, params)); err != nil {
		if gone := c.w.err(); gone != nil {
			return nil, gone
		}
		return nil, err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return nil, c.w.err()
		}
		return m, nil
	case <-ctx.Done():
		// the server can stop working on it
		note, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": map[string]any{"requestId": id, "reason": "the agent's call ended"}})
		go func() {
			c2, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = c.send(c2, note)
		}()
		return nil, errors.New("it didn't answer in time")
	}
}

func (c *streamConn) alive() bool { return c.w.err() == nil }

func (c *streamConn) said() serverSays { return c.says }

func (c *streamConn) close() {
	c.once.Do(func() {
		c.w.end(errHubStopped)
		c.stopped()
	})
}

// dialStdio starts the command s runs, as the check starts it.
func dialStdio(s *Server, changed func()) (*streamConn, error) {
	if run := inProcess(s); run != nil {
		return dialInProcess(run, changed), nil
	}
	// the hub's server lives until the hub ends it, not with a request
	tree, stdin, stdout, errs, stop, bad := startServer(context.Background(), s, "", "")
	if bad != nil {
		return nil, healthErr(*bad)
	}
	var exitErr error
	exited, read := make(chan struct{}), make(chan struct{})
	before, grace := beforeServerRead, proc.OutputGrace
	go func() {
		exitErr = tree.Wait()
		close(exited)
		closeOut(stdout, read, grace)
	}()
	var wmu sync.Mutex
	c := &streamConn{}
	c.send = func(_ context.Context, b []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		_, err := stdin.Write(append(b, '\n'))
		return err
	}
	c.stopped = func() {
		// asked to end first, as an agent leaving it does: its stdin
		// closed; then its tree, whatever it started
		stdin.Close()
		select {
		case <-exited:
		case <-time.After(time.Second):
		}
		select {
		case <-tree.Stop(2 * time.Second):
		case <-time.After(5 * time.Second):
		}
		stop()
	}
	go func() {
		before(exited)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), messageMost)
		for sc.Scan() {
			c.read(sc.Bytes(), changed)
		}
		close(read)
		// its output ended: it is ending, and says why once it has
		select {
		case <-exited:
			c.w.end(healthErr(exitHealth(exitErr, errs)))
		case <-time.After(2 * time.Second):
			c.w.end(errors.New("it closed its output: " + errs.last()))
		}
	}()
	return c, nil
}

// dialSSE opens s's event stream, which names where to post to.
func dialSSE(ctx context.Context, s *Server, changed func()) (*streamConn, error) {
	hdr, bad := remoteHeaders(ctx, s)
	if bad != nil {
		return nil, healthErr(*bad)
	}
	stream, cancel := context.WithCancel(context.Background())
	// the stream outlives the dial, which only bounds its start
	unbind := context.AfterFunc(ctx, cancel)
	req, err := http.NewRequestWithContext(stream, http.MethodGet, s.URL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := checkClient.Do(req)
	if err != nil {
		cancel()
		return nil, healthErr(netHealth(ctx, err))
	}
	if res.StatusCode/100 != 2 {
		res.Body.Close()
		cancel()
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return nil, healthErr(refused(res))
		}
		return nil, healthErr(statusHealth(res))
	}
	events := sseEvents(res.Body, stream.Done())
	var endpoint *url.URL
	for endpoint == nil {
		e, ok := <-events
		if !ok {
			res.Body.Close()
			cancel()
			if ctx.Err() != nil {
				return nil, errors.New("it didn't open its event stream in time")
			}
			return nil, errors.New("its event stream ended")
		}
		if e.name == "endpoint" {
			if endpoint, err = sseEndpoint(s.URL, res, e.data); err != nil {
				res.Body.Close()
				cancel()
				return nil, errors.New("endpoint: " + err.Error())
			}
		}
	}
	unbind()
	c := &streamConn{}
	c.send = func(ctx context.Context, b []byte) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(b))
		if err != nil {
			return err
		}
		for k, v := range hdr {
			req.Header[k] = v
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := checkClient.Do(req)
		if err != nil {
			return healthErr(netHealth(ctx, err))
		}
		io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		res.Body.Close()
		if res.StatusCode/100 != 2 {
			if res.StatusCode == 401 || res.StatusCode == 403 {
				return healthErr(refused(res))
			}
			return healthErr(statusHealth(res))
		}
		return nil
	}
	c.stopped = func() { cancel(); res.Body.Close() }
	go func() {
		for e := range events {
			if e.name == "" || e.name == "message" {
				c.read([]byte(e.data), changed)
			}
		}
		c.w.end(errors.New("its event stream ended"))
	}()
	return c, nil
}

// httpConn is a streamable HTTP server's session, held by the hub.
type httpConn struct {
	c   *httpSession
	ids atomic.Int64
	// reopen is held while a session the server forgot is opened again
	reopen sync.Mutex
	// ended ends with the connection: its event stream with it (watch)
	ended context.Context
	end   context.CancelFunc
}

func dialHTTP(ctx context.Context, s *Server) (*httpConn, error) {
	c, bad := newHTTPSession(ctx, s)
	if bad != nil {
		return nil, healthErr(*bad)
	}
	c.hub = true
	if h := c.initialize(ctx); h != nil {
		return nil, healthErr(*h)
	}
	hc := &httpConn{c: c}
	hc.ended, hc.end = context.WithCancel(context.Background())
	hc.ids.Store(1)
	return hc, nil
}

func (h *httpConn) said() serverSays {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return saysOf(h.c.init)
}

func (h *httpConn) ask(ctx context.Context, method string, params any) (*rpcMsg, error) {
	for try := 0; ; try++ {
		id := int(h.ids.Add(1))
		h.c.mu.Lock()
		session := h.c.session
		h.c.mu.Unlock()
		m, bad := h.c.call(ctx, id, request(id, method, params))
		if bad == nil && m.Error != nil && m.Error.Code == codeHeaderMismatch && method == "tools/call" && try == 0 {
			// its headers for a tool's arguments weren't the ones it
			// takes: its tools are listed again, for theirs, and the call
			// asked again (streamable-http.mdx, "Server Behavior")
			h.relist(ctx)
			continue
		}
		if bad == nil {
			// a token renewed and taken is one to renew again next time
			// it runs out
			h.c.mu.Lock()
			h.c.renewed = false
			h.c.mu.Unlock()
			return m, nil
		}
		// a session the server no longer knows (it restarted) is opened
		// again, once
		if bad.Code == http.StatusNotFound && session != "" && try == 0 {
			h.reopen.Lock()
			h.c.mu.Lock()
			same := h.c.session == session
			if same {
				h.c.session = ""
			}
			h.c.mu.Unlock()
			var again *ServerHealth
			if same {
				again = h.c.initialize(ctx)
			}
			h.reopen.Unlock()
			if again != nil {
				return nil, healthErr(*again)
			}
			continue
		}
		return nil, healthErr(*bad)
	}
}

// relist lists a server's tools again, for the arguments each takes as
// headers (httpSession.headerTools).
func (h *httpConn) relist(ctx context.Context) {
	cursor := ""
	for page := 0; page < maxToolPages; page++ {
		var params any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		id := int(h.ids.Add(1))
		m, bad := h.c.call(ctx, id, request(id, "tools/list", params))
		if bad != nil || m.Error != nil {
			return
		}
		var r struct {
			NextCursor string `json:"nextCursor"`
		}
		if json.Unmarshal(m.Result, &r) != nil || r.NextCursor == "" || r.NextCursor == cursor {
			return
		}
		cursor = r.NextCursor
	}
}

func (h *httpConn) alive() bool { return true }

func (h *httpConn) close() { h.end(); h.c.end() }

var (
	_ hubConn = (*streamConn)(nil)
	_ hubConn = (*httpConn)(nil)
)

// hubFindsItself is the names of the agents the router gives every tool
// whole, as they search their MCP tools themselves (gateway.HubFindsItself),
// for the Tools on demand row to say: its words named four of the six
// (11-18). Which they are is asked each time, as the user can turn an
// agent's search off (#7349); an agent's name doesn't change while magpie
// runs, so the names are looked up once, and one not found is said by its
// id.
func hubFindsItself() []string {
	names := hubAgentNames()
	var out []string
	for _, id := range gateway.HubFindsItself() {
		out = append(out, cmp.Or(names[id], id))
	}
	return out
}

var hubAgentNames = sync.OnceValue(func() map[string]string {
	names := map[string]string{}
	for _, a := range append(apps(), agent.All()...) {
		if _, ok := names[a.ID]; !ok && a.WSL == "" {
			names[a.ID] = a.Name
		}
	}
	return names
})
