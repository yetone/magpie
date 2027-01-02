package gateway

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/tooldefaults"
	"github.com/yetone/magpie/internal/usage"
)

// The MCP hub (#2679): with the Library's switch on, magpie is the one MCP
// server an agent is given, at HubMCPPath<agent>, and it hands each call
// on to the Library server behind it, as Composio does. Its tools are
// those of the Library servers ticked for that agent, each named
// <server>__<tool>; the servers themselves (a command started once for
// every agent, a URL reached with magpie's sign-in) are the library's to
// run (library/mcp_hub.go), which sets MCPHub. It is guarded as
// magpie's other MCP servers are (serveMCP), and each call is held to the
// calling gateway key's limit (reserveFor). Tools only, for now: no
// resources or prompts.

// HubMCPPath is where the hub is served, the agent's id after it.
const HubMCPPath = "/mcp/magpie/hub/"

// HubProjectSep joins an agent's id and a project's key in the hub's
// address (claude~1a2b3c4d5e6f): the agent run in that project folder is
// given the project's set, the Library's ticks for the agent with the
// project's servers added and those it turned off left out.
const HubProjectSep = "~"

// HubAgentOf is the agent's id of a hub address's agent, without a
// project's key.
func HubAgentOf(agent string) string {
	id, _, _ := strings.Cut(agent, HubProjectSep)
	return id
}

// HubMCPAll is the hub for any other app (Cursor, VS Code, a script): one
// address with every server in the Library, ticked for an agent or not.
// It is the agent "" to Hub.
const HubMCPAll = "/mcp/magpie/hub"

// HubTool is one tool a Library server lists, as the hub gives it.
type HubTool struct {
	Server string // the Library server's name
	Tool   string // the tool's name on that server
	// Spec is the tool as the server listed it: its description,
	// inputSchema and the rest go to the agent as they are, its name
	// replaced
	Spec map[string]json.RawMessage
	// Roots: the server writes into the agent's project (magpie-image),
	// so a call is made with the agent's folders (HubCaller)
	Roots bool
	// Client: the server wants the caller's name (_meta["magpie/client"],
	// without workspace roots): another magpie's MCP router bridge, or a
	// custom server that opted in with PassClient (#10906)
	Client bool
	// Wait is how long a call of it waits for the server: the call
	// timeout the server has in the Library, 0 for hubCallWait
	Wait time.Duration
	// Own is the gateway's own route the tool is served at for this
	// caller (HubServer's Own, HubVisitor.Twin), "" for the Library's
	// server; set by the gateway, never the library
	Own string
	// Defaults are HubServer's, for a tool of Own's
	Defaults tooldefaults.Tools `json:"-"`
}

// HubCaller is who a call of a Roots tool is for: the folders the agent
// said are its, as file URIs (none for an agent on another machine, whose
// folders aren't here), and its User-Agent's product, the name the
// server's own requests go under.
//
// Session is which of the hub's callers the call is from (hubSession), for
// a server that keeps something per caller: Magpie Browser's tab, which
// two agents behind one router would otherwise share, the router running
// one `magpie mcp browser` for all of them.
//
// Base is the address a caller on another computer reaches the gateway
// at (imageMCPBase: MAGPIE_PUBLIC_URL, else the Host it called), "" for
// one on this computer: Magpie Artifacts' links are made at it, as a
// link to 127.0.0.1 opens nowhere but here (#7890). It names an address
// in an answer and decides nothing.
type HubCaller struct {
	Roots   []string
	Client  string
	Session string
	Base    string
	// Sent is the run a comment on a page started that the call is from
	// (sentRunOf), "" for any other
	Sent string
}

// The _meta keys a call of magpie's image server carries its caller in:
// the roots, a list of file URIs (an empty one when the agent has none
// here), and the client; and the one its result says the model it drew
// with in (provider/model), for the hub's row of the call.
const (
	HubRootsMeta  = "magpie/roots"
	HubClientMeta = "magpie/client"
	HubModelMeta  = "magpie/model"
	// HubSessionMeta is the _meta key a call carries its caller's session
	// in (HubCaller.Session), to Magpie Browser and to another magpie's
	// router, which passes it on as its own caller's
	HubSessionMeta = mcprelay.CallerSessionMeta
	// HubBaseMeta is the _meta key a call of Magpie Artifacts carries
	// HubCaller.Base in, for a caller on another computer
	HubBaseMeta = "magpie/base"
	// HubSentMeta is the one it carries HubCaller.Sent in
	HubSentMeta = "magpie/sent"
	// HubKeyMeta is the _meta key a call of Magpie Memory carries the id of
	// the gateway key its caller on another computer came with (HubVisitor.Key)
	// in, never the key itself: the call reaches the gateway as this
	// computer's own, which would know none of that caller's folders
	HubKeyMeta = "magpie/key"
)

type hubCallerKey struct{}

// WithHubCaller is ctx carrying caller c.
func WithHubCaller(ctx context.Context, c HubCaller) context.Context {
	return context.WithValue(ctx, hubCallerKey{}, c)
}

// HubCallerOf is the caller a hub call's ctx carries.
func HubCallerOf(ctx context.Context) HubCaller {
	c, _ := ctx.Value(hubCallerKey{}).(HubCaller)
	return c
}

// HubPrimitives is an optional extension implemented by MCP hubs that forward
// MCP resource and prompt RPCs (resources/list, resources/read, prompts/list,
// prompts/get) in addition to tool calls.
type HubPrimitives interface {
	Request(ctx context.Context, agentID, server, method string, params json.RawMessage) (json.RawMessage, error)
}

// Hub is the servers behind the hub: the library's.
type Hub interface {
	// On is whether the Library's switch is on: off, the hub lists no
	// tool and runs none
	On() bool
	// Tools are the tools of the servers ticked for agent (every server
	// in the Library for agent "", HubMCPAll's), but those turned off; a
	// server that couldn't be reached by ctx's end is left out
	Tools(ctx context.Context, agent string) []HubTool
	// Servers are the servers behind agent's tools, by name, each with
	// what it is for where magpie knows it; it starts none of them
	Servers(agent string) []HubServer
	// Call runs one tool of server for agent, and is its result as the
	// server gave it; an error is why it couldn't be run
	Call(ctx context.Context, agent, server, tool string, args json.RawMessage) (json.RawMessage, error)
	// Stop ends every server the hub started
	Stop()
	// Prune ends each server the hub started that the Library no longer
	// gives: the switch turned off, the server removed or edited, here or
	// by another magpie (the window, the CLI)
	Prune()
	// Met is told of an agent that connected to its own address from
	// another computer (hubMeet): one magpie knows that isn't on this
	// computer is recorded, and given the servers on the first time
	// (library/remote_agents.go)
	Met(agent string)
	// Version changes whenever a list the hub gives may have: a server
	// added, edited, removed or ticked, the switch, a server's tools
	// listed other than before. The hub's event stream (hubEvents) tells
	// its clients their tools changed when it does.
	Version() string
}

// HubServer is a server behind the hub as an agent is told of it: About
// is what it is for, "" when magpie doesn't know.
type HubServer struct {
	Name, About string
	// says is About in whole sentences, for the server a model is to use
	// first: the first of them is never cut (hubTold)
	says []string
	// Title is the name the server gives itself (initialize's
	// serverInfo.title), "" when it gives none: another magpie's router
	// says "Magpie MCP hub · <its name>"
	Title string
	// Tools are its tools as it last listed them, each with what its
	// description says first; Known is whether magpie has listed them for
	// the server as it is now
	Tools []HubToolNote
	Known bool
	// Bridge: the server is another magpie's router, which the library
	// gave a server of its own for being a Remote magpie
	// (library/bridge_mcp.go). A request from another magpie's router
	// (RouterHeader) isn't given it, so two magpies that have each other
	// never ask each other round.
	Bridge bool
	// HereOnly: the server acts as the user of this computer beyond what
	// its tools' arguments say: Magpie Browser (every site the user's
	// browser is signed in to), magpie's image server (it draws with this
	// magpie's own token, past a gateway key's models, accounts and
	// spend), and another magpie's router (which passes a call on to its
	// own). It is given only to a caller on this computer (HubVisitor),
	// Magpie Browser also to a keyed one elsewhere (Keyed), and Magpie
	// Memory to one elsewhere by a key let use it (Memory).
	HereOnly bool
	// Program: the server is a program run on this computer, with the
	// user's rights (a command, or a tools plugin), not an HTTP server
	// elsewhere. A gateway key held to some models, accounts or a spend
	// limit isn't given it from another computer; a key for MCP servers
	// only, held to no model, is (hubVisitor).
	Program bool
	// Keyed: the server is Magpie Browser, whose browsers are each this
	// computer's or a gateway key's (browser.go): given to this computer
	// and to another computer's caller with a key, and calls go to that
	// key's browsers only.
	Keyed bool
	// Memory: the server is Magpie Memory (`magpie mcp memory`), which
	// holds what is known about this computer's user and writes into
	// every agent's instructions here: given to this computer, and to
	// another computer's caller by a key the user let use it
	// (access.Key.Memory), as memoryReaches holds its own route.
	Memory bool
	// Own is the gateway's own route that serves what the server does to
	// a caller on another computer, held to its gateway key: magpie's
	// image server (`magpie mcp image`, ImageMCPPath), image recognition
	// (VisionMCPPath) and web search (SearchMCPPath). The program passes
	// each call on to that route as this computer's own; a keyed caller
	// from elsewhere is given the route itself instead (HubVisitor.Twin),
	// which answers it as it would at its own address. In Docker every
	// caller is one from elsewhere (ZeroRay_1995 on X: magpie-image was
	// never given at /mcp/magpie/hub there).
	Own string
	// Off are the tools turned off in the Library, left out of Own's
	Off []string
	// Defaults are the arguments the Library fills in for its tools
	// (tooldefaults), which Own's calls are given here; the library fills
	// in every other call itself. A value may be private: it goes to no
	// log and no list.
	Defaults tooldefaults.Tools `json:"-"`
	// Client: the server receives _meta["magpie/client"] (without workspace
	// roots): another magpie's router bridge or a PassClient server (#10906)
	Client bool
	// Wait is how long a call of its tools waits for it, as HubTool's
	Wait time.Duration
}

// HubVisitor is who a hub request is from, for what it is given of the
// servers behind it (HubServer's HereOnly and Program): Away, another
// computer, a tunnel or a web page; Held, by a gateway key held to some
// models, accounts or a spend limit. A caller on this computer is given
// every server. Key is the gateway key an Away visitor came with, whose
// browsers it is given (HubServer's Keyed).
type HubVisitor struct {
	Away, Held bool
	Key        string
	// Memory: an Away visitor by a key let use Magpie Memory
	// (access.Key.Memory), given that server (HubServer's Memory).
	Memory bool
}

// Gives is whether v is given s.
func (v HubVisitor) Gives(s HubServer) bool {
	if !v.Away || v.Twin(s) {
		return true
	}
	if s.Keyed {
		return v.Key != ""
	}
	if s.Memory {
		return v.Memory
	}
	return !s.HereOnly && !(v.Held && s.Program)
}

// Twin is whether v is given s at the gateway's own route (HubServer's
// Own), not the Library's program: a caller from elsewhere with a gateway
// key, which that route serves at its own address too, held to the key.
func (v HubVisitor) Twin(s HubServer) bool {
	return v.Away && v.Key != "" && s.Own != ""
}

// Runs is whether the Library's server s itself is run for v: given it,
// and not at the gateway's own route instead.
func (v HubVisitor) Runs(s HubServer) bool { return v.Gives(s) && !v.Twin(s) }

type hubVisitorKey struct{}

// WithHubVisitor is ctx a hub request of v.
func WithHubVisitor(ctx context.Context, v HubVisitor) context.Context {
	return context.WithValue(ctx, hubVisitorKey{}, v)
}

// HubVisitorOf is who ctx's hub request is from; a ctx with none (the
// gateway's own calls) is this computer's.
func HubVisitorOf(ctx context.Context) HubVisitor {
	v, _ := ctx.Value(hubVisitorKey{}).(HubVisitor)
	return v
}

// hubVisitor is who r is from (HubVisitor).
func hubVisitor(r *http.Request) HubVisitor {
	away := !local(r) || hubFromPage(r)
	held := access.Caller(r.Context())
	if held.ModelsOff() {
		// a key for MCP servers only (ifitscolorful on X) is held to no
		// model, not to some: no limit of its models is there for a
		// program to slip past, and its MCP list holds it to servers
		held.Models = nil
	}
	v := HubVisitor{Away: away, Held: away && nativeHeld(held)}
	if !local(r) && !hubFromPage(r) {
		v.Key = access.Caller(r.Context()).KeyID
		v.Memory = access.Caller(r.Context()).Memory
	}
	return v
}

// hubFromPage: a hub request is a web page's. The hub takes POST only, and a
// browser puts Origin on every POST (null under a no-referrer policy), puts
// Sec-Fetch-Site on it from a page it trusts, and sends a Mozilla/ agent
// always, none of which a page's script can take off. Sec-Fetch-Mode alone
// is not a page's mark: Node's fetch, which Alma's MCP client uses, sends
// it on every request with no Origin (the Alma report, chang_lochuan on X),
// and a page sends it only with an Origin as well, which this judges.
// Everything else fromBrowser reads stays as it was (heap, memory, join…).
// An Electron app's own fetch (Electron's net.fetch, PI-Desktop) carries
// Chromium's Mozilla/ agent and Sec-Fetch-Site: none, which it can't take
// off, and no Origin: from this computer, with the hub key magpie wrote
// into its entry (HubKey), which no page can know, it isn't a page. An
// Origin is a page's with the key too.
func hubFromPage(r *http.Request) bool {
	if r.Header.Get("Origin") != "" {
		return true
	}
	if r.Header.Get("Sec-Fetch-Site") == "" && !strings.HasPrefix(r.UserAgent(), "Mozilla/") {
		return false
	}
	return !hubKeyed(r)
}

// RouterHeader marks a request of magpie's own router to another magpie's
// (FromRouter). Its value is the routers the request has come through,
// each one's catalog.Self(), comma-separated (RouterVia); an older magpie
// sends "1".
const RouterHeader = "X-Magpie-Router"

// hubHopsMax is the most routers a request may have come through: past it,
// routers that each have the next behind them have come round (one an
// older magpie sends on with "1" too).
const hubHopsMax = 8

type fromRouterKey struct{}

// WithRouter is ctx a request of another magpie's router, which came
// through the routers via (RouterHeader's).
func WithRouter(ctx context.Context, via ...string) context.Context {
	return context.WithValue(ctx, fromRouterKey{}, append([]string{}, via...))
}

// FromRouter is whether ctx is a request of another magpie's router: the
// servers behind this one that are a Remote magpie's router (HubServer's
// Bridge) aren't listed or run for it.
func FromRouter(ctx context.Context) bool {
	_, on := ctx.Value(fromRouterKey{}).([]string)
	return on
}

// RouterVia is RouterHeader's value for a request this magpie's router
// sends on for the request of ctx: the routers ctx's came through, then
// this one.
func RouterVia(ctx context.Context) string {
	via, _ := ctx.Value(fromRouterKey{}).([]string)
	if len(via) > hubHopsMax {
		via = via[len(via)-hubHopsMax:]
	}
	return strings.Join(append(slices.Clone(via), catalog.Self()), ",")
}

// routerVia is the routers RouterHeader says r came through.
func routerVia(r *http.Request) []string {
	var via []string
	for _, v := range strings.Split(r.Header.Get(RouterHeader), ",") {
		if v = strings.TrimSpace(v); v != "" {
			via = append(via, v)
		}
	}
	return via
}

// routerLoop is whether a request that came through the routers via has
// come round: this router is one of them (a server in the Library at this
// magpie's own /mcp/magpie/hub, JiasongShao on X: each list asked the
// router again, without end, until threads and memory ran out), or more
// routers than hubHopsMax.
func routerLoop(via []string) bool {
	return len(via) > hubHopsMax || slices.Contains(via, catalog.Self())
}

const errHubLoop = "This is magpie's own MCP router, reached through itself: a server in magpie's Library points back at the router (an address under " + HubMCPAll + "), directly or through another magpie's. It gives nothing to itself, so the loop ends here; remove that server in magpie's Library → MCP."

// hubLoopCall answers a request of the router to itself (routerLoop): no
// server, no tool, and why.
func hubLoopCall(m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "magpie", "title": "Magpie MCP hub", "version": Version},
			"instructions":    errHubLoop,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": []any{}}, nil
	case "tools/call":
		return toolResult(errHubLoop, true), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// hubServersOf are the servers behind agent's tools, as the request of
// ctx is given them.
func hubServersOf(ctx context.Context, agent string) []HubServer {
	// a copy: the hub's own list isn't cut
	ss := slices.Clone(MCPHub.Servers(agent))
	if FromRouter(ctx) {
		ss = slices.DeleteFunc(ss, func(s HubServer) bool { return s.Bridge })
	}
	v, who := HubVisitorOf(ctx), access.Caller(ctx)
	ss = slices.DeleteFunc(ss, func(s HubServer) bool {
		ok, _ := who.MCPServer(s.Name)
		return !v.Gives(s) || !ok
	})
	noVideo := HubVideoRefusal(ctx) != ""
	for i, sv := range ss {
		// one given at the gateway's own route has the tools it lists
		// this caller
		if v.Twin(sv) {
			ss[i].Tools, ss[i].Known = nil, true
			for _, t := range hubOwnTools(ctx, sv) {
				var about string
				json.Unmarshal(t.Spec["description"], &about)
				ss[i].Tools = append(ss[i].Tools, HubToolNote{Name: t.Tool, About: about})
			}
			sv = ss[i]
		}
		// nor is a caller told of the tool that reads a video of this
		// computer when the router won't run it for it
		if noVideo && slices.ContainsFunc(sv.Tools, func(n HubToolNote) bool { return IsReadVideo(sv.Own, n.Name) }) {
			ss[i].Tools = slices.DeleteFunc(slices.Clone(sv.Tools), func(n HubToolNote) bool { return IsReadVideo(sv.Own, n.Name) })
			sv = ss[i]
		}
		// a key held to some tools of a server is told of those only
		if _, every := who.MCPServer(sv.Name); !every {
			ss[i].Tools = slices.DeleteFunc(slices.Clone(sv.Tools), func(n HubToolNote) bool { return !who.MCPAllows(sv.Name, n.Name) })
		}
	}
	return ss
}

// hubHeld are the servers behind agent's tools that the request of ctx
// isn't given, by why (Passings_z on X: a held key from the host of a
// Docker magpie was given 54 of 157 tools and told nothing). program: a
// program run here, to a key held to some models, accounts or a spend
// limit from elsewhere; here: one that acts as this computer's user;
// browser: Magpie Browser, to a caller from elsewhere with no key (a web
// page); memory: Magpie Memory, to a key not let use it. keyMCP counts
// those the calling key may not use (access.Key.MCP), never named, as the
// key's owner chose to keep them from whoever holds it. Another magpie's
// router isn't told of the Remote magpie's router it was kept from: that
// is no loss to anyone.
type hubHeld struct {
	program, here, browser, memory []string
	keyMCP                         int
}

func hubHeldOf(ctx context.Context, agent string) hubHeld {
	var h hubHeld
	if MCPHub == nil {
		return h
	}
	v, who := HubVisitorOf(ctx), access.Caller(ctx)
	for _, s := range MCPHub.Servers(agent) {
		if s.Bridge && FromRouter(ctx) {
			continue
		}
		if ok, _ := who.MCPServer(s.Name); !ok {
			h.keyMCP++
			continue
		}
		if v.Gives(s) {
			continue
		}
		switch hubHeldKind(s) {
		case "browser":
			h.browser = append(h.browser, s.Name)
		case "memory":
			h.memory = append(h.memory, s.Name)
		case "here":
			h.here = append(h.here, s.Name)
		default:
			h.program = append(h.program, s.Name)
		}
	}
	return h
}

// hubHeldNames is names for a line, cut at a name to about 160 characters.
func hubHeldNames(names []string) string {
	out := names[0]
	for i, n := range names[1:] {
		if runeLen(out)+runeLen(n) > 160 {
			return out + " and " + strconv.Itoa(len(names)-1-i) + " more"
		}
		out += ", " + n
	}
	return out
}

// hubHeldWhy is why servers of kind k are held back, as one sentence for
// one server and one for several, each saying what lets them through.
var hubHeldWhys = map[string][2]string{
	"program": {
		"It runs as a program on the computer magpie runs on, and this caller's gateway key, from another computer, has a model, account or spend limit. A key with no such limit, or a connection from that computer, is given it.",
		"They run as programs on the computer magpie runs on, and this caller's gateway key, from another computer, has a model, account or spend limit. A key with no such limit, or a connection from that computer, is given them.",
	},
	"here": {
		"It acts as the user of the computer magpie runs on, so only a caller on that computer is given it.",
		"They act as the user of the computer magpie runs on, so only a caller on that computer is given them.",
	},
	"browser": {
		"It is given to a caller on the computer magpie runs on, or to an app elsewhere with a gateway key.",
		"They are given to a caller on the computer magpie runs on, or to an app elsewhere with a gateway key.",
	},
	"memory": {
		"A gateway key from another computer is given it only when its owner lets the key use memory.",
		"A gateway key from another computer is given them only when its owner lets the key use memory.",
	},
}

func hubHeldSay(kind string, n int) string {
	if n == 1 {
		return hubHeldWhys[kind][0]
	}
	return hubHeldWhys[kind][1]
}

// say is a line for each kind of server held back, "" when none is.
func (h hubHeld) say() string {
	var out []string
	for _, k := range []struct {
		names []string
		kind  string
	}{{h.program, "program"}, {h.here, "here"}, {h.browser, "browser"}, {h.memory, "memory"}} {
		if len(k.names) > 0 {
			out = append(out, "Not given to this caller: "+hubHeldNames(k.names)+". "+hubHeldSay(k.kind, len(k.names)))
		}
	}
	if h.keyMCP == 1 {
		out = append(out, "This gateway key may use only some MCP servers here; 1 more is left out.")
	} else if h.keyMCP > 1 {
		out = append(out, "This gateway key may use only some MCP servers here; "+strconv.Itoa(h.keyMCP)+" more are left out.")
	}
	return strings.Join(out, "\n")
}

// hubHeldKind is which of hubHeld's kinds s is, for a visitor not given it.
func hubHeldKind(s HubServer) string {
	switch {
	case s.Keyed:
		return "browser"
	case s.Memory:
		return "memory"
	case s.HereOnly:
		return "here"
	}
	return "program"
}

// HubHeldReason is why a visitor that isn't given s (HubVisitor.Gives)
// isn't, and what would let it through, as one sentence.
func HubHeldReason(s HubServer) string { return hubHeldSay(hubHeldKind(s), 1) }

// hubHeldWhy is why a tools/call of name isn't run for the request of ctx,
// when name is a tool of a server held back from it (hubHeld): "" when it
// isn't one.
func hubHeldWhy(ctx context.Context, agent, name string) string {
	if MCPHub == nil {
		return ""
	}
	v, who := HubVisitorOf(ctx), access.Caller(ctx)
	for _, s := range MCPHub.Servers(agent) {
		tool, ok := strings.CutPrefix(name, unsafeToolChars.ReplaceAllString(s.Name, "-")+hubSep)
		if !ok || tool == "" || s.Bridge && FromRouter(ctx) {
			continue
		}
		if ok, _ := who.MCPServer(s.Name); !ok {
			return keyMCPServerRefused(who, s.Name)
		}
		if v.Gives(s) {
			continue
		}
		return "the MCP server " + s.Name + " isn't given to this caller. " + HubHeldReason(s)
	}
	return ""
}

// hubServes is whether the hub gives another magpie's router a server.
func hubServes() bool {
	return MCPHub != nil && MCPHub.On() && slices.ContainsFunc(MCPHub.Servers(""), func(s HubServer) bool { return !s.Bridge })
}

// HubToolNote is one tool of a server behind the hub, as the instructions
// name it: its name on that server, and the first clause of its
// description.
type HubToolNote struct{ Name, About string }

// MCPHub is set by the library; nil, the hub has no server.
var MCPHub Hub

// The hub's budgets: tools/list waits for the servers this long (a server
// still starting is left out, and listed once it has), and a call this
// long, under the 60s an MCP client waits for an answer, for the agent to
// be told which server didn't answer rather than its own timeout. A
// server with a call timeout of its own in the Library is waited for
// that long instead (hubWait), and the agents magpie gives the hub are
// given a timeout past it where their config takes one
// (library.hubServerFor).
var (
	hubListWait = 40 * time.Second
	hubCallWait = 50 * time.Second
)

// HubCallWait is how long the hub waits for a call of a server with no
// call timeout of its own.
func HubCallWait() time.Duration { return hubCallWait }

// HubListWait is how long the hub's tools/list waits for the servers.
func HubListWait() time.Duration { return hubListWait }

// hubWait is how long a call of a server whose own call timeout is d
// waits: d, else hubCallWait.
func hubWait(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return hubCallWait
}

// hubLate is why a call of a server whose own call timeout is d ended
// unanswered: the wait it ran out of, and where a longer one is set.
func hubLate(d time.Duration) string {
	if d > 0 {
		return "it didn't answer in " + hubSecs(d) + ", the call timeout it has in magpie's Library"
	}
	return "it didn't answer in " + hubSecs(hubCallWait) + "; a longer call timeout can be given to it in magpie's Library → MCP, under Advanced"
}

// hubSecs is d in seconds, as the Library's call timeout is set (300s,
// not 5m0s); a wait under a second, a test's, as it is.
func hubSecs(d time.Duration) string {
	if d >= time.Second && d%time.Second == 0 {
		return strconv.FormatInt(int64(d/time.Second), 10) + "s"
	}
	return d.String()
}

// hubBody matches the largest built-in server reachable through the hub
// (artifactsMCPBody for 64 MiB inline publishes, #10471; visionMCPBody for
// 32 MiB inline images).
const hubBody = artifactsMCPBody

const errHubOff = "magpie's MCP hub is off, so it runs no server's tools: turn it on in magpie's Library → MCP"

func (s *Server) hubMCP(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("agent")
	if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		if mcpServes(w, r, "magpie's MCP hub", hubServerName) {
			s.hubEvents(w, r)
		}
		return
	}
	if r.Header.Get(RouterHeader) != "" {
		via := routerVia(r)
		if routerLoop(via) {
			serveMCP(w, r, "magpie's MCP hub", "magpie", 4<<20, func(_ *http.Request, m mcpMessage) (any, map[string]any) {
				return hubLoopCall(m)
			})
			return
		}
		r = r.WithContext(WithRouter(r.Context(), via...))
	}
	r = withToolSkills(r.WithContext(WithHubVisitor(r.Context(), hubVisitor(r))))
	r = r.WithContext(s.withHubOwn(r.Context(), r))
	serveMCP(w, r, "magpie's MCP hub", "magpie", hubBody, func(r *http.Request, m mcpMessage) (any, map[string]any) {
		return s.hubMCPCall(r, agent, m)
	})
}

// hubTool is one tool as the hub names it.
type hubTool struct {
	HubTool
	name string
	// unlisted is one its server didn't list, asked of it all the same
	// (hubToolNamed)
	unlisted bool
}

// HubEntry is the name of the one entry the hub is given to an agent by:
// Claude Code has a hub tool as mcp__<HubEntry>__<HubToolName>.
const HubEntry = "magpie"

// hubSep is between a server's name and its tool's in the hub's names.
const hubSep = "__"

// hubNamed names ts <server>__<tool>, in the characters MCP clients take
// and 64 of them at most, a name two would share told apart by a number.
func hubNamed(ts []HubTool) []hubTool {
	out := make([]hubTool, 0, len(ts))
	names := givenNames{}
	for _, t := range ts {
		name := names.free(unsafeToolChars.ReplaceAllString(t.Server, "-") + hubSep + unsafeToolChars.ReplaceAllString(t.Tool, "-"))
		out = append(out, hubTool{HubTool: t, name: name})
	}
	return out
}

func hubTools(ctx context.Context, agent string) []hubTool {
	if MCPHub == nil || !MCPHub.On() {
		return nil
	}
	// a server the caller isn't given (HubVisitor) is neither listed nor,
	// as calls are found in this list (hubToolNamed), run; one given at
	// the gateway's own route (Twin) is listed as that route lists it
	v, kept := HubVisitorOf(ctx), map[string]bool{}
	var twins []HubServer
	for _, s := range MCPHub.Servers(agent) {
		if !v.Runs(s) {
			kept[s.Name] = true
		}
		if v.Twin(s) && !(s.Bridge && FromRouter(ctx)) {
			twins = append(twins, s)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, hubListWait)
	defer cancel()
	// nor is one the calling gateway key may not use (access.Key.MCP)
	who := access.Caller(ctx)
	ts := slices.Clone(MCPHub.Tools(ctx, agent))
	for _, s := range twins {
		ts = append(ts, hubOwnTools(ctx, s)...)
	}
	ts = slices.DeleteFunc(ts, func(t HubTool) bool {
		return (t.Own == "" && kept[t.Server]) || !who.MCPAllows(t.Server, t.Tool)
	})
	return hubNamed(ts)
}

// hubLineMax is how much of the instructions' first line an agent is sure
// to show its model: Pi shows a server as that line, cut at 250 characters
// (extensions/mcp, MAX_SERVER_DESCRIPTION_CHARS), and an agent that lists
// the router's tools only once they are searched for knows of the servers
// behind it from this line alone (a Pi asked about a GitHub repository
// cloned it instead of asking DeepWiki, 11-01).
const hubLineMax = 250

// hubSayMax is how long the instructions are at most, in characters: half
// the 4096 Claude Code keeps of a server's instructions, so a model given
// several routers reads a few lines of each. The lines that describe each
// server take what the rest leaves.
const hubSayMax = 2000

// What Magpie Memory is for, as a model is told it. The Library's card says
// it to the user, and a line cut to fit kept of it "Agents search it." and
// not when: a model asked for something said before read another server's
// API reference instead (cheez_ai on X). So the first sentence is when to
// search it, whole however short the line, and its first clause is all
// HubLine says; of the others as many as fit.
const (
	hubMemoryWhen  = "Search it first, when you start a task and before you ask the user something they may have told you."
	hubMemoryHolds = "It holds their preferences, rules and what each project needs, shared by every agent."
	hubMemorySave  = "Save what they ask you to remember."
)

// hubTold are ss as a model is told of them: Magpie Memory first, with
// what is said of it above, then the others in their order. Without it, or
// with its search turned off, they are ss.
func hubTold(ss []HubServer) []HubServer {
	has := func(s HubServer, tool string) bool {
		return len(s.Tools) == 0 || slices.ContainsFunc(s.Tools, func(t HubToolNote) bool { return t.Name == tool })
	}
	i := slices.IndexFunc(ss, func(s HubServer) bool { return s.Memory && has(s, memorySearchTool) })
	if i < 0 || len(ss[0].says) > 0 {
		return ss
	}
	m := ss[i]
	m.says = []string{hubMemoryWhen, hubMemoryHolds}
	if has(m, memorySaveTool) {
		m.says = append(m.says, hubMemorySave)
	}
	m.About = strings.Join(m.says, " ")
	return slices.Concat([]HubServer{m}, ss[:i], ss[i+1:])
}

// hubWhole is as many of the sentences said as fit in n characters, the
// first whatever n is, without the last one's full stop.
func hubWhole(said []string, n int) string {
	kept := 1
	for kept < len(said) && runeLen(strings.Join(said[:kept+1], " ")) <= n {
		kept++
	}
	return strings.TrimSuffix(strings.Join(said[:kept], " "), ".")
}

// hubLineLeast is how many characters s's line takes with its first
// sentence and its tools by name.
func hubLineLeast(s HubServer) int {
	s.says = s.says[:1]
	s.About = s.says[0]
	s.Tools = slices.Clone(s.Tools)
	for i := range s.Tools {
		s.Tools[i].About = ""
	}
	return runeLen(hubServerLine(s, 1<<20))
}

// hubAbout is the instructions: HubLine, then here (what the router says
// of where it is, when it has a name), then a line for each server with
// what it is for and its tools (hubDetails), then tail, within hubSayMax.
// With no server it is tail, then here.
func hubAbout(ss []HubServer, here, tail string) string {
	if len(ss) == 0 {
		if here != "" {
			return tail + " " + here
		}
		return tail
	}
	out := HubLine(ss) + "\n"
	if here != "" {
		out += here + "\n"
	}
	return out + hubDetails(ss, hubSayMax-runeLen(out)-runeLen(tail)) + tail
}

// hubDetails is a line for each server that magpie knows anything of,
// within room characters in all: its name, its own title, what it is for,
// and its tools, each with the first clause of its description. A line
// too long for its share says its tools by name only, then as many of
// them as fit; the room a short line leaves goes to the others. Magpie
// Memory's comes first and says at least when to search it (hubTold).
func hubDetails(ss []HubServer, room int) string {
	ss = hubTold(ss)
	order := make([]int, 0, len(ss))
	full := make([]string, len(ss))
	for i, s := range ss {
		if full[i] = hubServerLine(s, 1<<20); full[i] != "" {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		// the one with sentences of its own, then the one with less to say
		return cmp.Or(min(len(ss[b].says), 1)-min(len(ss[a].says), 1), runeLen(full[a])-runeLen(full[b]))
	})
	lines := make([]string, len(ss))
	left := room
	for j, i := range order {
		share := left/(len(order)-j) - len("\n")
		if len(ss[i].says) > 0 {
			share = max(share, min(hubLineLeast(ss[i]), left-len("\n")))
		}
		if l := hubServerLine(ss[i], share); l != "" {
			lines[i] = l
			left -= runeLen(l) + len("\n")
		}
	}
	var out strings.Builder
	for _, l := range lines {
		if l != "" {
			out.WriteString(l + "\n")
		}
	}
	return out.String()
}

// hubServerLine is s's line in at most room characters: "- name (title):
// what it is for. Tools: name__a (what a does), __b.", "" when magpie
// knows nothing of it or not even its name fits. Its tools are named as
// hubToolsSaid says them: told a server and its tools' own names, a model
// put the two together its own way, tools["memory"].search (cheez_ai on X).
// The title is left out when it only spells the name another way.
func hubServerLine(s HubServer, room int) string {
	head := "- " + s.Name
	if t := oneLine(s.Title); t != "" && hubLetters(t) != hubLetters(s.Name) {
		head += " (" + t + ")"
	}
	about := strings.TrimSuffix(oneLine(s.About), ".")
	if about == "" && len(s.Tools) == 0 {
		return ""
	}
	if runeLen(head)+len(": .") > room {
		return ""
	}
	say := func(about string, tools []string, more int) string {
		var parts []string
		if about != "" {
			parts = append(parts, about)
		}
		switch {
		case len(tools) == 0 && more > 0:
			parts = append(parts, strconv.Itoa(more)+" tools")
		case more > 0:
			parts = append(parts, "Tools: "+strings.Join(tools, ", ")+", and "+strconv.Itoa(more)+" more")
		case len(tools) > 0:
			parts = append(parts, "Tools: "+strings.Join(tools, ", "))
		}
		return head + ": " + strings.Join(parts, ". ") + "."
	}
	names := hubToolsSaid(s)
	described := slices.Clone(names)
	for i, t := range s.Tools {
		if a := hubToolClause(t.About); a != "" {
			described[i] += " (" + a + ")"
		}
	}
	for _, tools := range [][]string{described, names} {
		if l := say(about, tools, 0); runeLen(l) <= room {
			return l
		}
	}
	// too long: what it is for in half the room at most, then as many
	// names as fit, the rest counted
	if about != "" {
		if n := room/2 - runeLen(head) - len(": ."); len(s.says) > 0 {
			about = hubWhole(s.says, n)
		} else if n < 12 {
			about = ""
		} else {
			about = strings.TrimRight(strings.TrimSuffix(hubCut(about, n), "…"), ".:;")
		}
	}
	for kept := len(names); kept >= 0; kept-- {
		if l := say(about, names[:kept], len(names)-kept); runeLen(l) <= room {
			return l
		}
	}
	if about != "" {
		return hubCut(say(about, nil, 0), room)
	}
	return ""
}

// hubToolsSaid are s's tools as the texts of the router name them: the
// first by the whole name it is called by, <server>__<tool>, the others by
// their part of it, __<tool>, which with the server's part before it is
// theirs (call_tool and run_code take it alone too, hubCallNamed). Every
// request carries these texts, and each name whole would say the server's
// again for each tool.
func hubToolsSaid(s HubServer) []string {
	said := make([]string, len(s.Tools))
	for i, t := range s.Tools {
		said[i] = HubToolName(s.Name, t.Name)
		if i > 0 {
			said[i] = hubToolPart(s.Name, said[i])
		}
	}
	return said
}

// hubToolPart is the tool's part of name, one of server's tools as the hub
// names it, with hubSep before it: __memory_save of
// magpie-memory__memory_save. It is name itself when cutName left no part
// of the tool's.
func hubToolPart(server, name string) string {
	part, ok := strings.CutPrefix(name, unsafeToolChars.ReplaceAllString(server, "-"))
	if !ok || !strings.HasPrefix(part, hubSep) {
		return name
	}
	return part
}

// hubLetters is s's letters and digits, in lower case: "Magpie Memory" is
// magpie-memory.
func hubLetters(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// hubToolClause is what a tool's description says first, in a few words:
// a router's own "[name] " before it left out, since the line names the
// server already.
func hubToolClause(d string) string {
	d = oneLine(d)
	if strings.HasPrefix(d, "[") {
		if i := strings.Index(d, "] "); i > 0 {
			d = d[i+2:]
		}
	}
	return hubCut(hubClause(d), 80)
}

// oneLine is s with every run of spaces and line breaks one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// HubLine is one line naming the servers behind the hub, each with what
// it is for cut to fit hubLineMax, Magpie Memory first (hubTold): "" when
// there is none.
func HubLine(ss []HubServer) string {
	if len(ss) == 0 {
		return ""
	}
	const head = "Tools of "
	const room = hubLineMax - len(".")
	ss = hubTold(ss)
	short := make([]string, len(ss))
	for i, s := range ss {
		// another magpie's router says "Tools of a (…), b.": the line
		// says "Tools of" once
		short[i] = hubClause(strings.TrimPrefix(oneLine(s.About), head))
	}
	line := func(abouts []string, kept int) string {
		parts := make([]string, 0, kept+1)
		for i, s := range ss[:kept] {
			if abouts[i] != "" {
				parts = append(parts, s.Name+" ("+abouts[i]+")")
			} else {
				parts = append(parts, s.Name)
			}
		}
		if n := len(ss) - kept; n > 0 {
			parts = append(parts, "and "+strconv.Itoa(n)+" more")
		}
		return head + strings.Join(parts, ", ")
	}
	// the names first: as many as fit, the rest counted. Magpie Memory's
	// has its words with it, whole, however many the others are
	abouts := make([]string, len(ss))
	for i, s := range ss {
		if len(s.says) > 0 {
			abouts[i] = short[i]
		}
	}
	kept := len(ss)
	for kept > 0 && runeLen(line(abouts, kept)) > room {
		kept--
	}
	// what's left goes to the abouts, the short ones whole, the rest an
	// equal share, cut at a word; a share too small to say anything is none
	left := room - runeLen(line(abouts, kept))
	order := make([]int, 0, kept)
	for i := range kept {
		if short[i] != "" && abouts[i] == "" {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return runeLen(short[a]) - runeLen(short[b]) })
	for j, i := range order {
		share := left/(len(order)-j) - len(" ()")
		if share < 12 {
			continue
		}
		abouts[i] = hubCut(short[i], share)
		left -= runeLen(abouts[i]) + len(" ()")
	}
	return line(abouts, kept) + "."
}

// hubClause is the first part of a description: up to its first comma,
// colon, semicolon or full stop outside brackets, on one line, so another
// magpie's "Tools of a (what a is for, …), b." isn't cut inside a's.
func hubClause(s string) string {
	s = oneLine(s)
	depth := 0
	for i, c := range s {
		switch {
		case c == '(' || c == '[':
			depth++
		case (c == ')' || c == ']') && depth > 0:
			depth--
		case depth == 0 && i > 0 && (c == ',' || c == ':' || c == ';' || c == '.' && strings.HasPrefix(s[i:], ". ")):
			return strings.TrimSuffix(s[:i], ".")
		}
	}
	return strings.TrimSuffix(s, ".")
}

// hubCut is s in at most n characters, cut at a word with an ellipsis.
func hubCut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	c := string(r[:n-1])
	if i := strings.LastIndex(c, " "); i > 0 {
		c = c[:i]
	}
	return strings.TrimRight(c, " ,") + "…"
}

func runeLen(s string) int { return len([]rune(s)) }

// hubDescribeWait is how long initialize waits for the tools of servers
// magpie hasn't listed yet (one just added, edited or signed in to), to
// name them in its instructions: the agent's tools/list, which comes next,
// waits for the same servers anyway. One not listed by then is named
// without its tools, and with them to the next agent that connects.
var hubDescribeWait = 5 * time.Second

// hubServersFor are the servers behind agent's tools, as the instructions
// describe them, their tools listed first when magpie hasn't yet.
func hubServersFor(ctx context.Context, agent string) []HubServer {
	ss := hubServersOf(ctx, agent)
	if !MCPHub.On() || !slices.ContainsFunc(ss, func(s HubServer) bool { return !s.Known }) {
		return ss
	}
	wait, cancel := context.WithTimeout(ctx, hubDescribeWait)
	defer cancel()
	MCPHub.Tools(wait, agent)
	return hubServersOf(ctx, agent)
}

// hubMeet tells the Library of an agent on another computer that
// connected to its own address (Hub.Met): a magpie in Docker has none of
// the agents that use its router (bitxeno303 on X: DeepSeek Harness on
// their own computer had no tools at /mcp/magpie/hub/dsh), and nothing
// could be ticked for one. A request from this computer, a web page's, or
// another magpie's router is no agent of another computer's.
func hubMeet(r *http.Request, agent string) {
	if agent == "" || MCPHub == nil || local(r) || hubFromPage(r) || FromRouter(r.Context()) {
		return
	}
	MCPHub.Met(HubAgentOf(agent))
}

func (s *Server) hubMCPCall(r *http.Request, agent string, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize", "tools/list":
		hubMeet(r, agent)
	}
	switch m.Method {
	case "initialize":
		// the session id first, as what is kept of a client is kept by it
		hubMarkVersion(r, agent, m.Params)
		// what of a server's questions it answers (hub_ask.go)
		hubMet(r, agent, m.Params)
		say := "The tools of the MCP servers in magpie's Library that are switched on for this agent, each named <server>__<tool>. Add servers, or switch them on for an agent, in magpie's Library → MCP."
		if agent == "" {
			say = "The tools of every MCP server in magpie's Library, each named <server>__<tool>. Add servers in magpie's Library → MCP."
		}
		title, here := "Magpie MCP hub", ""
		if w := hubWhere(r); w != "" {
			here = "This router: " + w + ". Each of its tools' descriptions starts with [" + w + "]; when another MCP server gives the same tools, choose between them by this."
			title += " · " + w
		}
		var ss []HubServer
		if MCPHub != nil {
			ss = hubServersFor(r.Context(), agent)
		}
		if hubOnDemandTo(r, agent, hubToolCount(ss)) {
			say += hubOnDemandSay
		}
		if hubCodeOn(hubToolCount(ss)) {
			say += hubCodeSay
		}
		// what this caller isn't given, and why, so a key that sees fewer
		// tools than the computer does isn't left to guess
		if held := hubHeldOf(r.Context(), agent).say(); held != "" {
			say += "\n" + held
		}
		say = hubAbout(ss, here, say)
		// the Library's skills, for an agent on another computer
		// (hub_skills.go): a line of their own, past hubSayMax
		if give, why := hubSkillsFor(r); give {
			if line := hubSkillsLineFor(hubSkillsOfAgent(agent)); line != "" {
				say += "\n" + line
			}
		} else if why != "" {
			say += "\n" + why
		}
		if MCPHub == nil || !MCPHub.On() {
			say = errHubOff
		}
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			// logging: the servers' log lines are relayed during a call
			// (hub_notes.go), at the level the client sets
			"capabilities": map[string]any{"tools": map[string]any{"listChanged": true}, "logging": map[string]any{}},
			"serverInfo":   map[string]any{"name": "magpie", "title": title, "version": Version},
			"instructions": say,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "logging/setLevel":
		return hubSetLevel(r, agent, m.Params)
	case "tools/list":
		ts := hubTools(r.Context(), agent)
		where := hubWhere(r)
		onDemand := hubOnDemandTo(r, agent, len(ts))
		var list []any
		if onDemand {
			// hubTools ran, so each server's tools are as just listed
			for _, t := range hubOnDemandSpecs(where, hubServersOf(r.Context(), agent)) {
				list = append(list, t)
			}
			for _, t := range ts {
				if hubAlwaysLoaded(t) {
					list = append(list, hubSpecOf(t, where))
				}
			}
		} else {
			list = make([]any, 0, len(ts)+1)
			for _, t := range ts {
				list = append(list, hubSpecOf(t, where))
			}
		}
		if hubCodeOn(len(ts)) {
			list = append(list, hubCodeSpec(where, onDemand, hubSkillsGiven(r, agent), hubSaveWhy(r) == "", hubCodeBudget(ts)))
		}
		if give, _ := hubSkillsFor(r); give && len(hubSkillsOfAgent(agent)) > 0 {
			list = append(list, hubSkillSpec(where))
		}
		return map[string]any{"tools": list}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      hubCallMeta     `json:"_meta"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		if MCPHub == nil || !MCPHub.On() {
			return toolResult(errHubOff, true), nil
		}
		if p.Name == hubSkillTool {
			if give, why := hubSkillsFor(r); give {
				return hubSkillGet(agent, p.Arguments), nil
			} else if why != "" {
				return toolResult(why, true), nil
			}
		}
		ts := hubTools(r.Context(), agent)
		// the two tools an agent given its tools on demand calls them by
		// (hub_ondemand.go), taken whatever it was given: what it lists
		// can change between its list and its call
		switch p.Name {
		case hubFindTool:
			return hubFind(ts, p.Arguments, hubWhere(r)), nil
		case hubCodeTool:
			if hubCodeOn(len(ts)) {
				// its tools' log lines, not their progress: one token's
				// progress only grows, and a script runs several tools
				r, end := withHubRelay(r, agent, p.Meta.ProgressToken, false)
				defer end()
				return s.hubCodeRun(r, agent, ts, p.Arguments, p.Meta), nil
			}
		}
		// the server's progress and log lines on this call's stream, for
		// an agent that asked for them (hub_notes.go); ended before the
		// result is written
		r, end := withHubRelay(r, agent, p.Meta.ProgressToken, true)
		defer end()
		if p.Name == hubCallTool {
			return s.hubCallByName(r, agent, ts, p.Arguments, p.Meta), nil
		}
		if t, ok := hubToolNamed(r.Context(), ts, agent, p.Name); ok {
			return hubSayListed(s.hubCall(r, agent, t, p.Arguments, p.Meta), ts, t), nil
		}
		if why := hubHeldWhy(r.Context(), agent, p.Name); why != "" {
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": " + why}
		}
		if agent == "" {
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": no MCP server in magpie's Library gives it"}
		}
		return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name + ": no MCP server switched on for " + HubAgentOf(agent) + " in magpie's Library gives it"}
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}

// hubToolNamed is the tool name calls: one ts lists, or else a tool of a
// server switched on for agent that its name starts with, <server>__<tool>,
// which the server itself is asked for. An agent lists the tools once, and
// a server's list can change after: magpie updated, Magpie Browser's
// browser_tabs became the browser tool's tabs action, and it still takes
// the old name (7e201ce20). A server whose list failed just now is asked
// the same way, and either says why it can't run the tool.
func hubToolNamed(ctx context.Context, ts []hubTool, agent, name string) (hubTool, bool) {
	for _, t := range ts {
		if t.name == name {
			return t, true
		}
	}
	var found []hubTool
	for _, sv := range hubServersOf(ctx, agent) {
		tool, ok := strings.CutPrefix(name, unsafeToolChars.ReplaceAllString(sv.Name, "-")+hubSep)
		if !ok || tool == "" {
			continue
		}
		if !access.Caller(ctx).MCPAllows(sv.Name, tool) {
			continue
		}
		t := hubTool{HubTool: HubTool{Server: sv.Name, Tool: tool, Client: sv.Client, Wait: sv.Wait}, name: name, unlisted: true}
		if HubVisitorOf(ctx).Twin(sv) {
			if slices.Contains(sv.Off, tool) {
				continue
			}
			t.Own, t.Defaults = sv.Own, sv.Defaults
		}
		for _, l := range ts {
			if l.Server == sv.Name {
				t.Roots = l.Roots
				t.Client = t.Client || l.Client
				break
			}
		}
		found = append(found, t)
	}
	// two servers of one name in the hub's characters: which is meant isn't known
	if len(found) != 1 {
		return hubTool{}, false
	}
	return found[0], true
}

// hubCall runs t for the caller r is: its session, and for a tool that
// reads them, its workspaces and client (HubCaller).
func (s *Server) hubCall(r *http.Request, agent string, t hubTool, args json.RawMessage, meta hubCallMeta) any {
	c := HubCaller{Session: hubSession(r, agent, meta)}
	if v := hubVisitor(r); v.Away && v.Key != "" {
		// its browser is its key's, whatever session it names (browser.go)
		c.Session = keyedSession(v.Key, c.Session)
	}
	if t.Roots {
		c.Roots = hubRoots(r, meta)
	}
	if t.Roots || t.Client {
		c.Client = hubCallerClient(r, agent, meta)
	}
	if !local(r) {
		c.Base = imageMCPBase(r)
	}
	if run := sentRunOf(r, cmp.Or(hubCallerClient(r, agent, meta), HubAgentOf(agent)), ""); run != nil {
		c.Sent = run.key
	}
	r = r.WithContext(WithHubCaller(r.Context(), c))
	return s.hubMCPRun(r, agent, t, args)
}

// hubMCPRun runs one tool on its server, held to the calling gateway key's
// limit. A server that is down or doesn't answer in time is an error
// result naming it, never a wait past the client's.
func (s *Server) hubMCPRun(r *http.Request, agent string, t hubTool, args json.RawMessage) any {
	// the request log names the Library's server, and the agent the hub is mounted for
	use := mcpUseOf(r.Context())
	use.on(t.Server)
	use.as(HubAgentOf(agent))
	use.named(t.name)
	// every hub call comes here: a tool the gateway key may not use is
	// refused whichever way it was found
	if who := access.Caller(r.Context()); !who.MCPAllows(t.Server, t.Tool) {
		return toolResult(keyMCPToolRefused(who, t.Server, t.Tool), true)
	}
	// so is one that isn't open to a run a comment started; the servers run
	// by a command are the Library's to judge (Call)
	if t.Own != "" && t.Own != SearchMCPPath && HubCallerOf(r.Context()).Sent != "" {
		return toolResult(SentClosed, true)
	}
	release, err := reserveFor(access.Caller(r.Context()), int64(len(args)), "", limitClock())
	if err != nil {
		return toolResult(err.Error(), true)
	}
	defer release()
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage(`{}`)
	}
	// for an agent that answers a server's questions (hub_ask.go) or asks
	// for progress (hub_notes.go), the wait is held while the user is asked
	// and reset on notifications/progress up to hubProgressCap; for any
	// other, it is the call's fixed deadline, as the server is told
	note, progress := HubNoteOf(r.Context())
	answers := hubAnswers(r, agent)
	callWait := hubWait(t.Wait)
	var ctx context.Context
	var cancel context.CancelFunc
	var wait *hubWaitTimer
	if answers || progress {
		ctx, cancel = context.WithCancel(r.Context())
		var capWait time.Duration
		if progress {
			capWait = max(callWait, hubProgressCap)
		}
		wait = newHubWaitTimer(callWait, capWait, cancel)
		defer wait.stop()
	} else {
		ctx, cancel = context.WithTimeout(r.Context(), callWait)
	}
	defer cancel()
	if progress {
		ctx = WithHubNote(ctx, func(method string, params json.RawMessage) {
			if method == "notifications/progress" {
				wait.pulse()
			}
			note(method, params)
		}, true)
	}
	if t.Own != "" {
		// the gateway's own route, as a call at its own address
		return s.hubOwnRun(r.WithContext(ctx), t, args)
	}
	if ask := hubAsker(r, agent, t.Server, wait); ask != nil {
		ctx = WithHubAsk(ctx, ask)
	}
	res, err := MCPHub.Call(ctx, agent, t.Server, t.Tool, args)
	if err != nil {
		why := err.Error()
		if ctx.Err() != nil && r.Context().Err() == nil {
			why = hubLate(t.Wait)
		}
		return toolResult("The MCP server "+t.Server+" couldn't run "+t.Tool+": "+why, true)
	}
	if t.Roots {
		// magpie's image server draws through the gateway on its own
		// connection, so its result names the model for this call's row
		var m struct {
			Meta struct {
				Model string `json:"magpie/model"`
			} `json:"_meta"`
		}
		json.Unmarshal(res, &m)
		use.usedRef(m.Meta.Model)
	}
	return res
}

// hubCallMeta is what of a tool call's _meta the hub reads: the thread
// Codex names its calls by, and the workspaces its turn metadata names
// (the git repositories it works in, keyed by their folder).
type hubCallMeta struct {
	ThreadID string `json:"threadId"`
	// ProgressToken is the agent's, for the server's progress on this
	// call (hubRelay)
	ProgressToken json.RawMessage `json:"progressToken"`
	// Session is the caller's session as another magpie's router passed
	// it on (HubSessionMeta)
	Session string `json:"magpie/session"`
	// Client is the upstream caller's name as another magpie's router passed
	// it on (HubClientMeta, #10906)
	Client string `json:"magpie/client"`
	Turn   struct {
		Workspaces map[string]json.RawMessage `json:"workspaces"`
	} `json:"x-codex-turn-metadata"`
}

// hubSession is which caller of the hub r is: the session another
// magpie's router names, which is its own caller's (that router reaches
// this one on one connection for all of them), else the session this
// client was given at initialize (serveMCP), else none, and the server
// then keeps one thing for every caller, as before clients were told
// apart. A caller can name any session, but each is only a tab of the
// user's browser, which a caller can pick by its id anyway.
func hubSession(r *http.Request, agent string, meta hubCallMeta) string {
	if v := boundedSession(meta.Session); v != "" {
		return v
	}
	if v := boundedSession(r.Header.Get("Mcp-Session-Id")); v != "" {
		return "hub-" + agent + "-" + v
	}
	return ""
}

// mcpSessionPrefix starts every session id magpie gives out.
const mcpSessionPrefix = "magpie-"

// newMCPSession is a session id for a client of one of magpie's MCP
// servers.
func newMCPSession() string { return mcpSessionPrefix + rand.Text() }

// hubWhere is what the router says of itself to the agent of r, for an
// agent given the same tools by two routers (one in China, one in Los
// Angeles) to tell them apart: the user's own words (settings'
// RouterNote, set under the router's switch), else this computer's name
// to an agent on another computer. An agent on this computer with no
// words set is told nothing: there it is the router at hand, and the
// computer's name stays off its prompts.
func hubWhere(r *http.Request) string {
	if n := settings.CleanRouterNote(settings.Ref().RouterNote); n != "" {
		return n
	}
	if !local(r) {
		return hostName()
	}
	return ""
}

// HostName is this computer's name, what the router says of itself to an
// agent on another computer when the user set no words of their own.
func HostName() string { return hostName() }

// hubRootsWait is how long the agent is given to say its roots.
var hubRootsWait = 3 * time.Second

// hubRoots are the folders of the agent calling, as file URIs: what it
// answers roots/list with, asked on the call's own stream (Claude Code
// answers), else the workspaces of Codex's turn the call names, else the
// folder of the Codex thread it names (Codex declares no roots, and
// answers none). An agent on another machine has none here.
func hubRoots(r *http.Request, meta hubCallMeta) []string {
	if !local(r) {
		return nil
	}
	var roots []string
	if m, err := askClient(r.Context(), "roots/list", nil, hubRootsWait); err == nil && len(m.Result) > 0 {
		var res struct {
			Roots []struct {
				URI string `json:"uri"`
			} `json:"roots"`
		}
		json.Unmarshal(m.Result, &res)
		for _, root := range res.Roots {
			if strings.HasPrefix(root.URI, "file:") {
				roots = append(roots, root.URI)
			}
		}
	}
	if len(roots) == 0 {
		// what the call says itself first; a thread's rollout is read
		// only when it says no workspace (a folder that isn't a repository)
		for _, dir := range slices.Sorted(maps.Keys(meta.Turn.Workspaces)) {
			if filepath.IsAbs(dir) {
				roots = append(roots, fileURI(dir))
			}
		}
	}
	if len(roots) == 0 && meta.ThreadID != "" {
		if dir := sessions.CodexThreadCwd(meta.ThreadID); dir != "" {
			roots = append(roots, fileURI(dir))
		}
	}
	return roots
}

// fileURI is the file:// URI of folder dir: file:///C:/p for C:\p.
func fileURI(dir string) string {
	p := filepath.ToSlash(dir)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// hubClient is the product a request's User-Agent starts with
// (claude-code/2.1.314, codex-mcp-client/0.165.0). One that names no
// product of its own, only an HTTP library or runtime (Pi's and
// OpenCode's MCP clients fetch as node or Bun), a browser or Electron
// (PI-Desktop), or nothing, is the agent the router's address is for
// (HubMCPPath<agent>, the entry magpie wrote into that agent's config),
// when it is for one: else Magpie Artifacts and Memory keep nobody, and a
// comment on a page Pi published went to Claude Code (czr on Discord).
// hubCallerClient resolves the caller's name for HubCaller.Client: when the
// call arrived from another magpie's router (FromRouter), preserve the
// upstream client name it forwarded in _meta["magpie/client"] (#10906) so
// downstream servers behind a hub bridge see the original agent instead of
// only the local router; otherwise derive it from r and agent via hubClient.
func hubCallerClient(r *http.Request, agent string, meta hubCallMeta) string {
	if FromRouter(r.Context()) {
		if v := boundedClient(meta.Client); v != "" {
			return v
		}
	}
	return hubClient(r, agent)
}

// boundedClient keeps a forwarded _meta["magpie/client"] value printable,
// single-line and bounded to 128 bytes.
func boundedClient(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) > 128 {
		v = v[:128]
	}
	if strings.IndexFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return ""
	}
	return v
}

func hubClient(r *http.Request, agent string) string {
	ua := strings.TrimSpace(r.Header.Get("User-Agent"))
	c, _, _ := strings.Cut(ua, " ")
	c = agentKept(c)
	if id := HubAgentOf(agent); id != "" {
		if a := usage.AgentOf(ua); a == "other" || usage.IsLibrary(a) {
			return id
		}
	}
	return c
}

// hubPruneEvery is how often the gateway ends the servers the hub no
// longer gives. An agent given the servers' own entries again never asks
// the hub, so it is looked for, not waited for.
var hubPruneEvery = 5 * time.Second

// keepHubPruned prunes the hub's servers while ctx lasts.
func keepHubPruned(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(hubPruneEvery):
			if MCPHub != nil {
				MCPHub.Prune()
			}
		}
	}
}

// StopHub ends the servers the hub started: magpie is stopping.
func StopHub() {
	if MCPHub != nil {
		MCPHub.Stop()
	}
}
