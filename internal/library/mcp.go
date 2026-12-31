package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	toml "github.com/pelletier/go-toml/v2"
	"github.com/tidwall/jsonc"
	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/claudelock"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/imagemcp"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/tooldefaults"
)

// Server is one MCP server: a command magpie's agents start, or a URL they
// reach.
type Server struct {
	Name   string `json:"name"`
	Bundle string `json:"bundle,omitempty"` // the Claude Code plugin it came with (plugin.go)
	// Transport is stdio for a command, http (streamable) or sse for a URL.
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Agents    []string          `json:"agents"`
	// DisabledTools are the server's tools its agents leave out, by the
	// names the server gives them, written in each agent's own way where
	// it has one (mcp_tools_off.go)
	DisabledTools []string `json:"disabledTools,omitempty"`
	// ShownTools are the server's tools the user has its agents keep in
	// front of their model whole, never behind a tool search, by the names
	// the server gives them (nuzar_0 on X; mcp_tools_shown.go)
	ShownTools []string `json:"shownTools,omitempty"`
	// ToolDefaults are the arguments magpie fills in where a call leaves
	// them out, by tool and argument (rigentei on X), for a call that goes
	// through magpie: no agent has such a setting (mcp_tool_defaults.go)
	ToolDefaults tooldefaults.Tools `json:"toolDefaults,omitempty"`
	// OAuth is an OAuth app of the user's own that magpie signs in to the
	// server as, for one whose sign-in doesn't let magpie register itself
	// (GitHub's, 新v学员 on Discord). It is magpie's alone: the agents are
	// given the server as before.
	OAuth *OAuthApp `json:"oauth,omitempty"`
	// Accounts are further sets of headers for the server (Elorynth on X:
	// several keys, one in use), each laid over Headers, and Account is the
	// one the agents are given ("" for Headers as they are). magpie's own
	// OAuth sign-ins to the server have their accounts in mcpauth.
	Accounts []Account `json:"accounts,omitempty"`
	Account  string    `json:"account,omitempty"`
	// StartupTimeout is the seconds an agent waits for the server to start,
	// where it has an independent startup setting (startupKey, #3168,
	// #3536). 0 leaves the agent's own default.
	StartupTimeout int `json:"startupTimeout,omitempty"`
	// CallTimeout is the seconds a call of one of the server's tools may
	// take (steinxia on X): the MCP hub waits that long for it, not its
	// own 50s, and the agents given the server, or the hub with it, are
	// given a tool timeout past it where their config takes one
	// (callTimeoutOf). 0 leaves both as they were.
	CallTimeout int `json:"callTimeout,omitempty"`
	// IdleTimeout is the seconds a server magpie runs itself (through the
	// MCP hub, or for Codex at /mcp/run/) is kept with no call before it is
	// ended, 0 for magpie's own (hubIdle, runIdle); KeepAlive keeps it
	// until magpie stops or the server is edited (MasterYi on Discord:
	// chrome-devtools-mcp --autoConnect, whose Chrome asks again to allow
	// each new connection, and a heavy one ended sooner to free its
	// browser). An agent's own entry is never given either: the agent
	// runs that server.
	IdleTimeout int  `json:"idleTimeout,omitempty"`
	KeepAlive   bool `json:"keepAlive,omitempty"`
	// Local keeps the server to this computer (huhuy72219405 on X: a
	// server of a program or folder only this computer has). A backup or
	// a sync never carries it, and one coming in neither takes it away nor
	// puts another computer's of that name in its place (carry.go).
	Local bool `json:"local,omitempty"`
	// Plugin is the plugin (plugin.Name) whose tools the server is: the
	// gateway serves them at its URL, and the hub calls the plugin itself
	// (plugin_tools.go)
	Plugin string `json:"plugin,omitempty"`
	// Hidden is a server turned off in the Library (ServerOn), or a
	// plugin's whose tools were hidden from every agent on the Plugins
	// page (PluginServerOn, chengming0v0 on Discord): no agent is given
	// it, nor a project, nor an app at the MCP router's address. Paused are the agents it had, given back when it is shown
	// again. Both go once the server has an agent again (save).
	Hidden bool     `json:"hidden,omitempty"`
	Paused []string `json:"paused,omitempty"`
	// Bridge is the Remote magpie (its provider id) whose MCP router the
	// server is, given a server of its own (bridge_mcp.go)
	Bridge string `json:"bridge,omitempty"`
	// Hub is how the MCP hub (Library.MCPHub) gives the server: "" shares
	// it through the hub's one entry, as every server was before;
	// HubDirect keeps it the agents' own entry, written as with the hub
	// off, for a server that reads its project from the folder it is
	// started in, or keeps a session's state (#4382, cuipengcx90).
	Hub string `json:"hub,omitempty"`
	// PassClient opts this server in to receiving _meta["magpie/client"]
	// (the calling agent/client name, never workspace roots) on tools/call
	// through the MCP router (#10906).
	PassClient bool `json:"passClient,omitempty"`
	// Note is the user's own word on what the server is for (youyo.p on
	// Discord: with many of them, which is which). Only the library keeps
	// it, and a sync carries it; no agent is given it (TestNoteNeverGiven).
	Note string `json:"note,omitempty"`
	// OwnIcon is the picture the user gave the server as its icon, by
	// its name in ServerIconDir (server_icon.go). This computer's own: a
	// sync or a backup never carries it, and no agent is given it.
	OwnIcon string `json:"ownIcon,omitempty"`
	// Shared is set when this computer starts the server its own way
	// (#3836, #6426; jinpwng on X: one server on a Mac and in WSL, each
	// with its own path): Command, Args and Env are then this computer's,
	// and Shared is what a sync carries and brings for them. Never carried
	// itself (mcp_here.go).
	Shared *Start `json:"shared,omitempty"`

	// about is the hub entry's description, for an agent that shows a
	// server by one before it has connected (Pi, hubServerFor)
	about string

	// direct are the hub entry's tools Pi declares to its model whole
	// (piDirect)
	direct []string

	// startupWrote is the startup timeout magpie last wrote in the entry,
	// in seconds, 0 for none: any other value is the user's, and stays
	// (startupTheirs)
	startupWrote float64
	// callWrote is the tool timeout magpie last wrote in the entry, in
	// the entry's own unit (callKeys), 0 for none: one the entry has
	// otherwise is the user's, and stays (callTheirs)
	callWrote float64
	// directWrote are the tools magpie last declared whole in Pi's entry
	// (piDirect), nil for none: a toolExposure otherwise is the user's
	directWrote []string
}

// OAuthApp is an OAuth app made with a server's vendor, by the names
// Claude Code gives one (--client-id, --client-secret, --callback-port;
// "oauth": {"clientId", "callbackPort"}).
type OAuthApp struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
	// CallbackPort is the port of the callback URL the app was made with;
	// 0 for one made with http://localhost/callback, which takes any
	CallbackPort int `json:"callbackPort,omitempty"`
}

// Remote reports whether the server is reached by URL.
func (s *Server) Remote() bool { return s.Transport == "http" || s.Transport == "sse" }

// ServerOf is a server as it is typed: a URL, or a command and its
// arguments.
func ServerOf(name string, cmd []string) (Server, error) {
	s := Server{Name: name, Agents: []string{}}
	switch {
	case len(cmd) == 0:
		return s, fmt.Errorf("a URL or a command is needed")
	case strings.HasPrefix(cmd[0], "http://") || strings.HasPrefix(cmd[0], "https://"):
		if len(cmd) > 1 {
			return s, fmt.Errorf("a server by URL takes nothing after it")
		}
		s.Transport, s.URL = "http", cmd[0]
	default:
		s.Transport, s.Command, s.Args = "stdio", cmd[0], cmd[1:]
	}
	return s, nil
}

func (s *Server) check() error {
	if err := checkName("server", s.Name); err != nil {
		return err
	}
	s.Command, s.URL = strings.TrimSpace(s.Command), strings.TrimSpace(s.URL)
	switch s.Transport {
	case "stdio":
		if s.Command == "" {
			return fmt.Errorf("%s: a command is needed", s.Name)
		}
		s.Command, s.Args = spacedProgram(s.Command, s.Args)
		s.URL, s.Headers = "", nil
	case "http", "sse":
		if !strings.HasPrefix(s.URL, "http://") && !strings.HasPrefix(s.URL, "https://") {
			return fmt.Errorf("%s: the URL has to start with http:// or https://", s.Name)
		}
		s.Command, s.Args, s.Env = "", nil, nil
	default:
		return fmt.Errorf("%s: unknown transport %q", s.Name, s.Transport)
	}
	// only a synced command server has a start of its own here
	if s.Transport != "stdio" || s.Local {
		s.Shared = nil
	} else if s.Shared != nil {
		s.Shared.Command = strings.TrimSpace(s.Shared.Command)
		if s.Shared.Command == "" {
			return fmt.Errorf("%s: the synced command is empty", s.Name)
		}
		s.Shared.Command, s.Shared.Args = spacedProgram(s.Shared.Command, s.Shared.Args)
	}
	switch s.Hub {
	case "", "shared":
		s.Hub = ""
	case HubDirect:
	default:
		return fmt.Errorf("%s: unknown hub policy %q: shared or direct", s.Name, s.Hub)
	}
	// magpie signs in only to a streamable HTTP server
	if s.Transport != "http" {
		s.OAuth = nil
	} else if s.OAuth != nil {
		a := *s.OAuth
		a.ClientID, a.ClientSecret = strings.TrimSpace(a.ClientID), strings.TrimSpace(a.ClientSecret)
		if a.CallbackPort < 0 || a.CallbackPort > 65535 {
			return fmt.Errorf("%s: the callback port has to be from 1 to 65535", s.Name)
		}
		s.OAuth = &a
		if a.ClientID == "" {
			if a.ClientSecret != "" || a.CallbackPort != 0 {
				return fmt.Errorf("%s: the OAuth app needs its client ID", s.Name)
			}
			s.OAuth = nil
		}
	}
	if err := checkNote(&s.Note); err != nil {
		return fmt.Errorf("%s: %w", s.Name, err)
	}
	if s.StartupTimeout < 0 || s.StartupTimeout > maxStartupTimeout {
		return fmt.Errorf("%s: the startup timeout is between 0 (the agent's own) and %d seconds", s.Name, maxStartupTimeout)
	}
	if s.IdleTimeout < 0 || s.IdleTimeout > maxStartupTimeout {
		return fmt.Errorf("%s: the idle timeout is between 0 (magpie's own) and %d seconds", s.Name, maxStartupTimeout)
	}
	if s.CallTimeout < 0 || s.CallTimeout > maxStartupTimeout {
		return fmt.Errorf("%s: the call timeout is between 0 (magpie's own) and %d seconds", s.Name, maxStartupTimeout)
	}
	for k := range s.Env {
		if strings.TrimSpace(k) == "" {
			delete(s.Env, k)
		}
	}
	for k := range s.Headers {
		if strings.TrimSpace(k) == "" {
			delete(s.Headers, k)
		}
	}
	d, err := s.ToolDefaults.Clean()
	if err != nil {
		return fmt.Errorf("%s: %w", s.Name, err)
	}
	s.ToolDefaults = d
	return s.checkAccounts()
}

// spacedProgram is a program by full path that has spaces in it, typed
// as it is: "/Applications/Agent HUD.app/Contents/MacOS/Agent HUD --mcp"
// (zachzhao1984 on Discord), or C:\Program Files\… on Windows, which a
// command line split at each space makes /Applications/Agent and three
// arguments, a program that isn't there. When cmd is a full path to no
// file and cmd with the words after it, joined back by a space, is a
// program on this computer, that is the program and the rest are its
// arguments: the fewest words that make one, as Windows reads an unquoted
// path. A command that is there, a bare name, or a path no join makes a
// program are left as typed.
func spacedProgram(cmd string, args []string) (string, []string) {
	if len(args) == 0 || !filepath.IsAbs(cmd) || program(cmd) {
		return cmd, args
	}
	p := cmd
	for i, a := range args {
		p += " " + a
		if program(p) {
			return p, slices.Clone(args[i+1:])
		}
	}
	return cmd, args
}

// program is whether path is a file this computer can run.
func program(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode().Perm()&0o111 != 0
}

// same reports whether two definitions start the same server; which agents
// have it doesn't matter.
func (s *Server) same(o *Server) bool {
	return s.Transport == o.Transport && s.Command == o.Command && slices.Equal(s.Args, o.Args) &&
		maps.Equal(s.Env, o.Env) && s.URL == o.URL && maps.Equal(s.Headers, o.Headers) && s.about == o.about
}

// piDirect are the tools of s Pi is told to declare to its model as it
// does a built-in tool (toolExposure "direct", docs/mcp.md "Control tool
// exposure"), not behind codemode, whose prompt has a line for the
// server alone: told only that line, a Pi asked to draw an architecture
// used a skill of its own and never Magpie Artifacts (owner, 11-24).
// They are written while the entry has neither exposure nor toolExposure:
// either is the user's, and stays as they wrote it (merged, behind).
func piDirect(s *Server) []string {
	if s.Name == HubEntry {
		return s.direct
	}
	return shownDirect(s)
}

// ownDirect are the tools of magpie's own server s that are declared
// whole, never behind an agent's tool search: Artifacts' (artifactsDirect)
// and memory_search, which agents with their tools deferred never called
// (af3g453f on X: 304 memories in a week, no search).
func ownDirect(s *Server) []string {
	switch serverKey(s) {
	case artifactsKey:
		return artifactsDirect
	case memoryKey:
		return memoryDirect
	}
	return nil
}

// memoryKey is Magpie Memory's server as serverKey gives it, and
// memoryDirect its tools Pi declares to its model whole (the gateway's
// memorySearchTool, whose _meta marks it always loaded).
const memoryKey = "magpie mcp memory"

var memoryDirect = []string{"memory_search"}

// piDirectBefore is whether old's toolExposure is one magpie wrote
// before piDirect(s) changed: what it has down as written there
// (directWrote), or, from before it kept that, some of today's tools, each
// "direct", and nothing else (v0.1.4756 wrote publish_artifact alone).
// Anything else in it is the user's.
func piDirectBefore(s *Server, old map[string]any) bool {
	if _, ok := old["exposure"]; ok {
		return false
	}
	ex, ok := old["toolExposure"].(map[string]any)
	if !ok || len(ex) == 0 {
		return false
	}
	d := piDirect(s)
	if directAre(ex, s.directWrote) {
		return !directAre(ex, d)
	}
	for k, v := range ex {
		if v != "direct" || !slices.Contains(d, k) {
			return false
		}
	}
	return len(ex) < len(d)
}

// directAre is whether ex, a toolExposure, declares just the tools of want
// whole, and says nothing of any other.
func directAre(ex map[string]any, want []string) bool {
	if len(ex) != len(want) {
		return false
	}
	for _, n := range want {
		if ex[n] != "direct" {
			return false
		}
	}
	return true
}

// directWritten are the tools the entry magpie writes for s over old
// declares whole by magpie's word: none where the toolExposure in it is the
// user's.
func (f *mcpFile) directWritten(s *Server, old map[string]any) []string {
	if f.Format != fmtPiNative {
		return nil
	}
	d := piDirect(s)
	if len(d) == 0 {
		return nil
	}
	ex, _ := old["toolExposure"].(map[string]any)
	if piExposed(old) && !piDirectBefore(s, old) && (len(s.directWrote) == 0 || !directAre(ex, s.directWrote)) {
		return nil
	}
	return slices.Sorted(slices.Values(d))
}

// ---- each agent's own format ----------------------------------------------

type mcpFormat int

const (
	fmtClaude mcpFormat = iota
	fmtCodex
	fmtGemini
	fmtOpenCode
	fmtCursor
	fmtCopilot
	fmtCrush
	fmtGoose
	fmtPi
	fmtDesktop
	fmtZCode
	fmtDsh
	// fmtPiNative is the mcp.json Pi 0.99 reads itself (pimcp.go)
	fmtPiNative
	// fmtAntigravity is Antigravity's mcp_config.json: a remote server is
	// its serverUrl, whatever it speaks
	fmtAntigravity
	// fmtHermes is Hermes Agent's mcp_servers in its config.yaml: a url is
	// streamable HTTP unless transport says sse, a command stdio
	fmtHermes
	// fmtOmp is omp's mcp.json, and Qoder's settings.json: "type" says
	// http or sse beside a url, a command needs none
	fmtOmp
	// fmtKimi is Kimi Code's mcp.json, the Python kimi-cli's and the new
	// one's alike: "transport" http or sse beside a url
	fmtKimi
	// fmtDevin is Devin's mcp_config.json, a transport on every entry
	// (stdio, http, sse) as `devin mcp add` writes it
	fmtDevin
	// fmtGrok is Grok Build's [mcp_servers.<name>] tables in config.toml
	fmtGrok
	// fmtCline is Cline's CLI's cline_mcp_settings.json, where an entry's
	// transport is an object of its own (type stdio, streamableHttp, sse)
	fmtCline
	// fmtCommandCode is Command Code's mcp.json: transport stdio or http,
	// and enabled
	fmtCommandCode
	// fmtAlma is Alma's ~/.config/alma/mcp.json: a url is streamable HTTP
	// (SSE when that fails) unless transport says sse, a command stdio
	fmtAlma
	// fmtZed is Zed's settings.json context_servers: command/args/env, or
	// url/headers, which Zed speaks streamable HTTP to
	fmtZed
	// fmtKiro is Kiro CLI's ~/.kiro/settings/mcp.json: mcpServers of
	// command/args/env or url/headers — no type on an entry, its shape
	// saying which, and no way to name SSE (kiro.dev/docs/mcp/configuration)
	fmtKiro
	// fmtLiveAgent is LiveAgent's MCP settings, K-brain's
	// config.json.live-mcp.json: a list of servers, each by its id, stdio
	// or streamable HTTP (liveagent.go)
	fmtLiveAgent
	// fmtOpenClaw is OpenClaw's openclaw.json mcp.servers: command/args/
	// env, or url/headers with a transport, where a url with none is SSE
	// (OpenClaw 2026.11.6 docs/cli/mcp.md, McpServerSchema)
	fmtOpenClaw
	// fmtTrae is TRAE CN's User/mcp.json in its userData: mcpServers of
	// command/args/env or url/headers, no type on an entry, a url
	// streamable HTTP and no way to name SSE (TRAE CN 2.3.105403's
	// workbench)
	fmtTrae
	// fmtQwen is Qwen Code's settings.json mcpServers, Gemini CLI's shape
	// with SSE named: httpUrl is streamable HTTP in every version, while a
	// bare url is SSE to 0.28 and 0.29 (createTransport in
	// packages/core/src/tools/mcp-client.ts, v0.28.7, npm's latest, and
	// main 0011d3aa) and HTTP to 1.0, which takes SSE only with type "sse"
	// (createUrlTransport in packages/core/src/mcp/connector/transport/
	// url.ts, v1.0.0-preview.2; 0.28 and 0.29 ignore type). So SSE is url
	// with type "sse", which every version reads as SSE
	fmtQwen
	// fmtPIDesktop is PI-Desktop's servers folder, a file a server by its
	// id: stdio or streamable HTTP (pidesktop.go)
	fmtPIDesktop
	// fmtOi is oi's mcp.json in its config folder: servers (or, in a file
	// that has only them, mcpServers) of command/args/env or url/headers,
	// no type, and a credential only as a {"env": NAME} reference
	// (egoist/oi src/plane/mcp.zig, docs/mcp.md)
	fmtOi
	// fmtScience is Claude Science's local-mcp.json: a list of servers,
	// each by its name, a command alone (science.go)
	fmtScience
	// fmtFreehand is FreeHand's ~/.freehand/config.json, the file magpie
	// sets its model in: mcp_servers of command/args/env or url/headers,
	// no type or transport, and a url is streamable HTTP alone
	// (freehand/mcp.py; the file is read with json.loads, session.py)
	fmtFreehand
	// fmtJuggler is Juggler's mcp.json in its config folder: transport (or
	// type, an alias it folds onto transport) says http or sse beside a
	// url, and an entry with neither is stdio, a url or not
	// (cmd/juggler/mcp/config.go, juggler-ai/juggler v0.8.5)
	fmtJuggler
	// fmtFx is fx's ~/.fx/mcp.json (fx.go): a command with no type, a url
	// with type http or sse, under "mcp" or mcpServers (key)
	fmtFx
	// fmtAnte is Ante's ~/.ante/mcp.json ($ANTE_HOME/mcp.json), the file
	// shared by every profile that Ante reads and never writes: mcpServers
	// of command/args/env or url/headers, no type or transport (v0.4 says
	// to remove them), a url streamable HTTP and legacy SSE unsupported
	// (docs.antigma.ai, extend/mcp)
	fmtAnte
	// fmtDeepTutor is Open DeepTutor's data/user/settings/mcp.json in its
	// runtime home, the deployment's own servers: servers of a type
	// (stdio, sse or streamableHttp) with command/args/env or url/headers,
	// and a tool_timeout in seconds, 1 to 600. One name or value its
	// pydantic model refuses empties the whole file for it (DeepTutor
	// v1.7.7 deeptutor/services/mcp/config.py load_mcp_config)
	fmtDeepTutor
)

// mcpFile is the file an agent keeps its user-wide MCP servers in.
type mcpFile struct {
	Path   string
	Format mcpFormat
	// Key, when set, is the object the servers are kept under in place of
	// the format's own (key): oi's mcpServers in a file of the user's
	// that has no servers
	Key string
	// Also are files given the same servers, read from Path: dsh's other
	// profiles, pi-mcp-extension's mcp.json beside pi-mcp-adapter's file,
	// Claude Desktop's Claude-3p file, the .claude.json of each Claude
	// Code account Orca manages (each with the user's own fields in its
	// entry kept).
	Also []string
	// Extra are files servers are found in too, for bringing into the
	// library, but not written: Pi's mcp.json that pi-mcp-adapter no longer
	// reads, with what couldn't be moved from it.
	Extra []string
	// WSL: the agent runs in a WSL distro, where a Windows program isn't
	// one it can start, but for magpie's own (side); Distro is its name and
	// Home its $HOME as the distro spells it
	WSL          bool
	Distro, Home string
	// Literal: what reads the file reads no reference to a variable
	// (pi-mcp-extension), whatever its format's syntax (refsOf)
	Literal bool
	// NoCmdRefs: the agent reads no reference in a command or its args,
	// whatever its format's other agents do (Droid's, cmdRefs)
	NoCmdRefs bool
	// NoCallKey: the agent reads no tool timeout in an entry, whatever its
	// format's other agents do (WorkBuddy's and CodeBuddy's, callKeys)
	NoCallKey bool
	// Call is the agent's own tool timeout key, where it isn't its
	// format's (OmO's, AtomCode's)
	Call *callKey
	// locked: Claude Code saves the file under its lock, as it does
	// claudeJSON (an Orca account's, Also of that)
	locked bool
	// Managed are Claude Desktop's profiles of magpie's, where a remote
	// server goes (desktop_managed.go): none while it is off magpie's
	// gateway, which then reaches no remote server
	Managed []string
}

// takes is whether a server goes into the file: Claude Desktop's remote
// ones go into its profile instead (syncDesktopManaged).
func (f *mcpFile) takes(s *Server) bool {
	return f.Format != fmtDesktop || !s.Remote()
}

// files are every file the servers are written into.
func (f *mcpFile) files() []string {
	if f.Format == fmtPIDesktop {
		// a folder: its servers' files
		return piDesktopFiles(f.Path)
	}
	return append([]string{f.Path}, f.Also...)
}

// key is the object the servers are kept under.
func (f *mcpFile) key() string {
	if f.Key != "" {
		return f.Key
	}
	switch f.Format {
	case fmtOi, fmtDeepTutor:
		return "servers"
	case fmtCodex, fmtHermes, fmtGrok, fmtFreehand:
		return "mcp_servers"
	case fmtOpenCode, fmtCrush:
		return "mcp"
	case fmtGoose:
		return "extensions"
	case fmtZCode, fmtOpenClaw:
		return "mcp.servers"
	case fmtZed:
		return "context_servers"
	}
	return "mcpServers"
}

// deeptutorServerName is a server name DeepTutor takes
// (services/mcp/config.py _SERVER_NAME_RE): one it refuses empties its
// whole mcp.json, the user's own servers with it (load_mcp_config).
var deeptutorServerName = lazyre.New(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// errDeepTutorName is what the page says of a server whose name DeepTutor
// can't take.
var errDeepTutorName = errors.New("DeepTutor takes a server name that starts with a letter or digit, of at most 64 letters, digits, - and _")

// supports says why the agent can't reach a server, or nil when it can.
func (f *mcpFile) supports(s *Server) error {
	if f.Format == fmtDesktop && s.Remote() {
		// a remote one goes into the profile of magpie's it applies, while
		// it is on magpie's gateway (desktop_managed.go)
		if len(f.Managed) == 0 {
			return errNoRemote
		}
		if s.URL != "" && !desktopURLOK(s.URL) {
			return errDesktopURL
		}
	}
	if s.Transport == "sse" && (f.Format == fmtCodex || f.Format == fmtGoose || f.Format == fmtDsh || f.Format == fmtPiNative || f.Format == fmtGrok || f.Format == fmtCommandCode || f.Format == fmtZed || f.Format == fmtKiro || f.Format == fmtTrae || f.Format == fmtLiveAgent || f.Format == fmtPIDesktop || f.Format == fmtOi || f.Format == fmtFreehand || f.Format == fmtAnte) {
		return errNoSSE
	}
	if f.Format == fmtOi {
		if err := oiTakes(s); err != nil {
			return err
		}
	}
	if f.Format == fmtScience {
		if err := scienceTakes(s); err != nil {
			return err
		}
	}
	if f.Format == fmtFx {
		if err := fxTakes(s); err != nil {
			return err
		}
	}
	if f.Format == fmtDsh && s.Name != "" && !dshServerName.MatchString(s.Name) {
		return errDshName
	}
	if f.Format == fmtDeepTutor && s.Name != "" && !deeptutorServerName.MatchString(s.Name) {
		return errDeepTutorName
	}
	if f.Format == fmtPIDesktop {
		if s.Name != "" && !piDesktopIDRe.MatchString(s.Name) {
			return errPIDesktopName
		}
		if !s.Remote() && s.Command != "" && !piDesktopCommandOK(s.Command) {
			return errPIDesktopCommand
		}
	}
	if err := f.refsProblem(s); err != nil {
		return err
	}
	_, err := f.side(s)
	return err
}

// windowsPath is a program named as Windows names one: C:/…, a path with a
// backslash in it, or …/npx.cmd.
var windowsPath = lazyre.New(`^[A-Za-z]:[\\/]|\\|(?i)\.(?:exe|cmd|bat|ps1)$`)

// foreign says why an entry by the server's name that magpie can't read as
// a server is one it mustn't write over, or nil: Zed's server from an
// extension is its "settings" alone, which a command written beside it
// would take the place of, and taking the server off Zed then would take
// the extension's settings with it.
func (f *mcpFile) foreign(old map[string]any) error {
	if f.Format != fmtZed || old == nil {
		return nil
	}
	if _, ok := f.decode("", old); ok {
		return nil
	}
	return errZedExtension
}

var errZedExtension = errors.New("Zed has a server by this name from one of its extensions, which magpie leaves as it is: give the server another name to give it to Zed")

// errNoRemote is what the page says of an app that reaches only a server
// it runs itself (Claude Desktop off magpie's gateway, whose remote ones
// are its Connectors).
var errNoRemote = errors.New("no-remote")

// errNoSSE is what the page says of an agent that can't reach a server
// over SSE (Codex, Goose, DeepSeek Harness, Pi's own MCP, Grok Build — its
// type = "sse" is taken, but it speaks streamable HTTP to it all the same,
// Command Code, whose own add refuses sse, Zed, whose only remote transport
// POSTs to the url: crates/context_server/src/transport/http.rs, Kiro CLI,
// whose docs name no SSE at all, FreeHand, whose client speaks streamable
// HTTP alone: freehand/mcp.py).
var errNoSSE = errors.New("no-sse")

// ordered is a JSON object that keeps its keys in the order given, so an
// entry reads the way the agent's own would.
type ordered []kv

type kv struct {
	k string
	v any
}

func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.k)
		v, err := json.Marshal(e.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func strs(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func list(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}

// MarshalYAML writes the object as a YAML mapping in the same order.
func (o ordered) MarshalYAML() (any, error) {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for _, e := range o {
		var v yaml.Node
		if err := v.Encode(e.v); err != nil {
			return nil, err
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: e.k}, &v)
	}
	return n, nil
}

// selfTimeout is the seconds an agent waits for a tool of s: what
// magpie-image's video tool needs, at least two minutes for
// magpie-browser's, magpie-web-search's and magpie-vision's, else def.
func selfTimeout(s *Server, def int) int {
	if s.Name == selfServerName && s.Command != "" {
		return int(imagemcp.ToolTimeout().Seconds())
	}
	if (s.Name == searchServerName || s.Name == visionServerName) && s.Command != "" {
		// a search a searcher model answers, a slow page, or a look at a
		// big image takes a while
		return max(def, 120)
	}
	if s.Name == browserServerName && s.Command != "" {
		// a browser_wait waits up to a minute, and the page settles after
		return max(def, 120)
	}
	return def
}

// callWait is how long the MCP hub waits for a call of one of s's tools:
// its callSecs, 0 for the hub's own.
func (s *Server) callWait() time.Duration {
	return time.Duration(s.callSecs()) * time.Second
}

// callSecs is s's call timeout in seconds: its CallTimeout, else a plugin
// tools server's pluginCallWait; 0 for none.
func (s *Server) callSecs() int {
	if s.CallTimeout == 0 && s.Plugin != "" {
		return pluginCallWait()
	}
	return s.CallTimeout
}

// idleFor is how long a server magpie runs is kept with no call: its own
// IdleTimeout, else def; 0 with KeepAlive, which is never ended for it.
func (s *Server) idleFor(def time.Duration) time.Duration {
	switch {
	case s.KeepAlive:
		return 0
	case s.IdleTimeout > 0:
		return time.Duration(s.IdleTimeout) * time.Second
	}
	return def
}

// maxStartupTimeout is the longest startup timeout a server is given: a
// day, as a hook's timeout.
const maxStartupTimeout = 86400

// startupKey is an independent startup timeout in the agent's own entry,
// in seconds. These are not the shared request/tool timeouts (callKeys):
// Grok/Kigi's McpServerConfig.startup_timeout_sec, Hermes' connect_timeout
// in mcp_tool_discovery/transport.py, and Crush's MCPConfig.timeout in
// createSession and pingSession (RunTool uses its caller's context).
func (f *mcpFile) startupKey() string {
	switch f.Format {
	case fmtCodex, fmtGrok:
		return "startup_timeout_sec"
	case fmtHermes:
		return "connect_timeout"
	case fmtCrush:
		return "timeout"
	case fmtFx:
		// how long its start may take, in milliseconds, 30s unless set
		// (mcp_host/config.zig start_ms, mcp_contract.zig)
		return "startup_timeout_ms"
	}
	return ""
}

// startupPer is how many of the startup key's unit make a second.
func (f *mcpFile) startupPer() int {
	if f.Format == fmtFx {
		return 1000
	}
	return 1
}

// startupTheirs says whether old has a startup timeout magpie didn't
// write. Codex's legacy _ms is the user's too: it is read only without
// _sec. A field with any other value than magpie's last write stays.
func (f *mcpFile) startupTheirs(s *Server, old map[string]any) bool {
	if f.Format == fmtCodex {
		if _, ok := old["startup_timeout_ms"]; ok {
			return true
		}
	}
	v, ok := old[f.startupKey()]
	return ok && (s.startupWrote == 0 || !isNumber(v, s.startupWrote*float64(f.startupPer())))
}

// startupWritten records magpie's startup timeout in seconds for its next
// write: 0 for none. Existing Applied.Startup records keep the same unit.
func (f *mcpFile) startupWritten(s *Server, old map[string]any) float64 {
	if f.startupKey() == "" || f.startupTheirs(s, old) {
		return 0
	}
	return float64(s.StartupTimeout)
}

// startupBehind says whether an entry lacks the startup timeout
// magpie gives s, or has one magpie wrote that s no longer has.
func (f *mcpFile) startupBehind(s *Server, old map[string]any) bool {
	k := f.startupKey()
	if k == "" || f.startupTheirs(s, old) {
		return false
	}
	v, ok := old[k]
	if s.StartupTimeout == 0 {
		return ok
	}
	return !isNumber(v, float64(s.StartupTimeout*f.startupPer()))
}

// entryWrote is what magpie last wrote in a server's entry of the fields it
// keeps a record of: the startup timeout in seconds, the agent's tool
// timeout in its own unit (callKeys), and the tools declared whole to Pi
// (piDirect). One there other than these is the user's.
type entryWrote struct {
	startup, call float64
	direct        []string
}

// withWrote is s with what magpie last wrote in its entry.
func withWrote(s *Server, w entryWrote) *Server {
	if s.startupWrote == w.startup && s.callWrote == w.call && slices.Equal(s.directWrote, w.direct) {
		return s
	}
	c := *s
	c.startupWrote, c.callWrote, c.directWrote = w.startup, w.call, w.direct
	return &c
}

// written is what of the fields magpie keeps a record of are its own in
// the entry it writes for s over old.
func (f *mcpFile) written(s *Server, old map[string]any) entryWrote {
	return entryWrote{f.startupWritten(s, old), f.callWritten(s, old), f.directWritten(s, old)}
}

// wroteOf is what a record by server, Startup's, Calls' and Direct's, says
// magpie wrote in name's entry.
func wroteOf(startup, calls map[string]float64, direct map[string][]string, name string) entryWrote {
	return entryWrote{startup[name], calls[name], direct[name]}
}

// splitWrote is w as the three records, Startup's, Calls' and Direct's, each
// nil for none; a server with none is left out of each.
func splitWrote(w map[string]entryWrote) (startup, calls map[string]float64, direct map[string][]string) {
	for k, v := range w {
		if v.startup != 0 {
			if startup == nil {
				startup = map[string]float64{}
			}
			startup[k] = v.startup
		}
		if v.call != 0 {
			if calls == nil {
				calls = map[string]float64{}
			}
			calls[k] = v.call
		}
		if len(v.direct) > 0 {
			if direct == nil {
				direct = map[string][]string{}
			}
			direct[k] = v.direct
		}
	}
	return startup, calls, direct
}

// gooseOldTimeout is the timeout magpie wrote for every Goose server before
// magpie-image was given a longer one.
const gooseOldTimeout = 300

// behind says whether an entry magpie wrote before lacks the timeout it
// gives s now: its tool timeout isn't the one magpie gives s
// (callBehind: Codex's tool_timeout_sec missing, Goose's timeout still the
// gooseOldTimeout every server had), or the startup timeout isn't the
// one s has (startupBehind). A value the user chose is none of these, so
// it is left as it is.
func (f *mcpFile) behind(s *Server, old map[string]any) bool {
	if old != nil && f.startupBehind(s, old) {
		return true
	}
	// a key Codex refuses for the entry's transport stops Codex from
	// starting at all, so such an entry is written again without it
	if f.Format == fmtCodex && slices.ContainsFunc(codexRefused(s), func(k string) bool { _, ok := old[k]; return ok }) {
		return true
	}
	if f.Format == fmtPiNative && old != nil && (len(piDirect(s)) > 0 && !piExposed(old) || piDirectBefore(s, old)) {
		return true
	}
	return old != nil && f.callBehind(s, old)
}

// callKey is, for an agent whose entry for a server says how long the
// agent waits for one of its tools, that key; per is how many of its units
// make a second, most the longest the agent takes (0 for no cap), and def
// the seconds magpie writes for a server that has no CallTimeout. self is
// whether magpie's own servers that take a while are given theirs there
// (selfTimeout), as they were before the Library had a call timeout. Each
// is the agent's own name for it, from its source.
type callKey struct {
	key       string
	per, most int
	def       int
	self      bool
	// start: the key bounds the start and tools/list too, and the
	// agent's own bound for them is under the hub's tools/list wait, so
	// the hub's entry is given one past it (hubServerFor)
	start bool
}

// callKeys are the agents' callKey, by format. An agent not here has no
// such key in a server's entry: Crush's timeout bounds only the start and
// a ping (crush internal/agent/tools/mcp/init.go), Command Code reads the
// MCP_TOOL_TIMEOUT variable alone, and Devin, ZCode and TRAE CN document
// none (TRAE CN's RUN_MCP_TIMEOUT_MS is a variable in the server's own
// env), so magpie writes nothing for them. Nor for Alma (ten minutes,
// fixed: server-go/internal/mcpclient/manager.go), Claude Desktop (an
// admin policy's mcpToolTimeoutSec only) or LiveAgent, whose one
// timeoutMs bounds the start and a call alike and is the user's.
var callKeys = map[mcpFormat]callKey{
	// codex-rs/config/src/mcp_types.rs: tool_timeout_sec, 60s unless set
	fmtCodex: {key: "tool_timeout_sec", per: 1, self: true},
	// Goose's extension config: timeout in seconds, for every request
	// but initialize (agents/extension_manager resolve_timeout; 300 its
	// own)
	fmtGoose: {key: "timeout", per: 1, def: gooseOldTimeout, self: true},
	// mcp-transport-config: requestTimeoutMs, DEFAULT_REQUEST_TIMEOUT_MS
	// a minute
	fmtOpenClaw: {key: "requestTimeoutMs", per: 1000, self: true},
	// hermes-agent tools/mcp_tool_common.py: a server's timeout, in
	// seconds, bounds each tool call (300 unless set)
	fmtHermes: {key: "timeout", per: 1},
	// cline sdk/packages/shared/src/mcp.ts: timeout beside transport, in
	// seconds, 60 unless set and held to 1..3600
	fmtCline: {key: "timeout", per: 1, most: 3600},
	// Kimi Code's mcpCore config-schema.ts: toolTimeoutMs, the SDK's
	// minute unless set; the old kimi-cli and Bub, which read the same
	// mcp.json, keep a key they don't know and wait as they did
	fmtKimi: {key: "toolTimeoutMs", per: 1000},
	// zed settings_content/src/project.rs: a context server's timeout,
	// in seconds, for every request (60 unless set, 600 at most)
	fmtZed: {key: "timeout", per: 1, most: 600},
	// kiro.dev/docs/mcp/configuration: timeout, in milliseconds, each
	// request's (amazon-q-developer-cli custom_tool.rs, 120000 unless
	// set)
	fmtKiro: {key: "timeout", per: 1000},
	// docs.antigma.ai extend/mcp: timeout, in milliseconds, how long one
	// tool call may run (ten minutes when unset or 0)
	fmtAnte: {key: "timeout", per: 1000},
	// DeepTutor's tool_timeout, in seconds, how long one tool call may
	// run: 30 unless set, 1 to 600, and a value past either end empties
	// the whole file (services/mcp/config.py MCPServerConfig, manager.py
	// call_tool), so magpie's own slow servers are given theirs, held to
	// 600
	fmtDeepTutor: {key: "tool_timeout", per: 1, most: 600, self: true},
	// fx's operation_timeout_ms: how long a request may go without an
	// answer, in milliseconds (mcp_host/config.zig idle_ms, five minutes
	// unless set)
	fmtFx: {key: "operation_timeout_ms", per: 1000},
	// Claude Code's mcpServers: timeout, in milliseconds, a tool call's
	// whole (MCP_TOOL_TIMEOUT unless set; it lifts the five minutes a
	// call over HTTP may go without a word too). Droid reads the same
	// key (180000 unless set)
	fmtClaude: {key: "timeout", per: 1000},
	// Gemini CLI's mcpServers: timeout, in milliseconds, for a call and
	// the start alike (MCP_DEFAULT_TIMEOUT_MSEC, ten minutes, unless set)
	fmtGemini: {key: "timeout", per: 1000},
	// Qwen Code's is Gemini CLI's (MCPServerConfig.timeout, milliseconds,
	// in packages/core/src/config/mcp-server-config.ts)
	fmtQwen: {key: "timeout", per: 1000},
	// OpenCode's mcp: timeout, in milliseconds, for a call, the start
	// and the tool list (packages/opencode/src/mcp; v2 reads the number
	// as all three too, config/migrate.ts migrateMcpTimeout). Not start:
	// a number there bounds a call too, which v2 otherwise gives 12 hours
	// (core/src/mcp/client.ts), and the hub holds a call while its
	// server asks the user something (hub_ask.go)
	fmtOpenCode: {key: "timeout", per: 1000},
	// Copilot CLI's mcpServers: timeout, in milliseconds (180000 unless
	// set; `copilot mcp add --timeout`)
	fmtCopilot: {key: "timeout", per: 1000},
	// Grok Build's config.toml: tool_timeout_sec, in seconds (6000 unless
	// set); Kigi's is the same (kigi-config-types/src/mcp.rs)
	fmtGrok: {key: "tool_timeout_sec", per: 1},
	// Pi's own mcp.json: timeout, in seconds, each request's, a call's
	// too (pi-coding-agent docs/mcp.md, DEFAULT_TIMEOUT_SECONDS 60); mu's
	// is Pi's. OmO's is its own (targets.go)
	fmtPiNative: {key: "timeout", per: 1},
	// pi-mcp-adapter's and pi-mcp-extension's requestTimeoutMs, in
	// milliseconds, a call's and the start's (docs/servers.md;
	// config-compat.ts, 30000 unless set)
	fmtPi: {key: "requestTimeoutMs", per: 1000, start: true},
	// omp's timeout, in milliseconds, for every request it sends the
	// server (src/mcp/timeout.ts, a call ten minutes unless set); Qoder
	// reads the same key for a call (qodercli's bundle, MCP_TOOL_TIMEOUT
	// unless set). AtomCode's is its own (targets.go)
	fmtOmp: {key: "timeout", per: 1000},
	// @deepseek-ai/dsh-mcp-client's config: toolCallTimeoutMs, a tool
	// call's (lib/index.js, 60000 unless set)
	fmtDsh: {key: "toolCallTimeoutMs", per: 1000},
	// PI-Desktop's timeoutSeconds, 1 to 600: the start's bound, tools/list's
	// (each page is given the start's, 10s unless set: plugin-mcp.ts
	// handshake, MCP_CONNECT_TIMEOUT_MS), and a call's where it is over
	// the 100 seconds a call has unless set (user-mcp.ts createEntry;
	// mcp_servers.rs validate_config)
	fmtPIDesktop: {key: "timeoutSeconds", per: 1, most: 600, self: true, start: true},
}

// OmO's mcp.json takes requestTimeoutMs, in milliseconds, for a call
// (senpi docs/mcp.md, config-normalize.js; 30000 unless set), and refuses
// a key it doesn't know, Pi's timeout too.
var omoCallKey = callKey{key: "requestTimeoutMs", per: 1000}

// AtomCode's mcp.json takes timeout_ms, in milliseconds, for every
// request (crates/atomcode-capabilities/src/mcp/config.rs, 30000 unless
// set), not omp's timeout.
var atomCallKey = callKey{key: "timeout_ms", per: 1000, start: true}

// callKey is the agent's callKey, if it reads one.
func (f *mcpFile) callKey() (callKey, bool) {
	if f.NoCallKey {
		return callKey{}, false
	}
	if f.Call != nil {
		return *f.Call, true
	}
	k, ok := callKeys[f.Format]
	return k, ok
}

func (f *mcpFile) callKeyName() string {
	k, _ := f.callKey()
	return k.key
}

// callFor is the tool timeout magpie gives s in an entry of the agent's,
// in the entry's unit: s's callSecs, else selfTimeout's where the agent
// is given those; 0 for none, and for an agent with no such key.
func (f *mcpFile) callFor(s *Server) int {
	k, ok := f.callKey()
	if !ok {
		return 0
	}
	sec := s.callSecs()
	if sec == 0 && k.self {
		sec = selfTimeout(s, k.def)
	}
	if k.most > 0 {
		sec = min(sec, k.most)
	}
	return sec * k.per
}

// callTheirs says whether old, an entry of s's, has a tool timeout magpie
// didn't write: one other than the one magpie wrote last (callWrote), and
// than the selfTimeout magpie wrote for s before it kept that, or Goose's
// gooseOldTimeout. That one is the user's, and magpie's value never goes
// over it.
func (f *mcpFile) callTheirs(s *Server, old map[string]any) bool {
	k, ok := f.callKey()
	if !ok {
		return false
	}
	v, ok := old[k.key]
	if !ok {
		return false
	}
	if s.callWrote > 0 && isNumber(v, s.callWrote) {
		return false
	}
	if t := selfTimeout(s, k.def) * k.per; k.self && t > 0 && isNumber(v, float64(t)) {
		return false
	}
	return !(f.Format == fmtGoose && isNumber(v, gooseOldTimeout))
}

// callBehind says whether old lacks the tool timeout magpie gives s, or
// has one of magpie's that s no longer has.
func (f *mcpFile) callBehind(s *Server, old map[string]any) bool {
	k, ok := f.callKey()
	if !ok || f.callTheirs(s, old) {
		return false
	}
	want := f.callFor(s)
	v, ok := old[k.key]
	if !ok {
		return want != 0
	}
	return !isNumber(v, float64(want))
}

// callWritten is the tool timeout of magpie's in the entry it writes for
// s over old, for the next write to know it by: 0 for none.
func (f *mcpFile) callWritten(s *Server, old map[string]any) float64 {
	if f.callTheirs(s, old) {
		return 0
	}
	return float64(f.callFor(s))
}

// piExposed is whether a Pi entry says how its tools reach the model.
func piExposed(old map[string]any) bool {
	_, a := old["exposure"]
	_, b := old["toolExposure"]
	return a || b
}

func isNumber(v any, n float64) bool {
	switch x := v.(type) {
	case int:
		return float64(x) == n
	case int64:
		return float64(x) == n
	case uint64:
		return float64(x) == n
	case float64:
		return x == n
	}
	return false
}

// encode is the server as this agent writes it.
func (f *mcpFile) encode(s *Server) ordered {
	var o ordered
	// references to variables in the agent's own syntax (envref.go)
	r := f.refsOf()
	c := *s
	c.Headers, c.Env = mapTo(r.headers, s.Headers), mapTo(r.env, s.Env)
	s = &c
	add := func(k string, v any) { o = append(o, kv{k, v}) }
	optional := func(k string, m map[string]string) {
		if len(m) > 0 {
			add(k, m)
		}
	}
	switch f.Format {
	case fmtClaude, fmtCrush, fmtZCode:
		add("type", s.Transport)
		if s.Remote() {
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			add("env", strs(s.Env))
		}
	case fmtGemini, fmtQwen:
		switch s.Transport {
		case "http":
			add("httpUrl", s.URL)
			optional("headers", s.Headers)
		case "sse":
			if f.Format == fmtQwen {
				add("type", "sse")
			}
			add("url", s.URL)
			optional("headers", s.Headers)
		default:
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtOpenCode:
		if s.Remote() {
			add("type", "remote")
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("type", "local")
			add("command", append([]string{s.Command}, s.Args...))
			optional("environment", s.Env)
		}
		add("enabled", true)
	case fmtCursor, fmtDesktop, fmtZed:
		// Zed's own Add Local Server and Add Remote Server write these keys
		// (docs/src/ai/mcp.md); its settings read a command as the Stdio
		// form and a url as the Http one, with no "source" or "type"
		// (crates/settings_content/src/project.rs
		// ContextServerSettingsContent, zed-industries/zed 2c99f547)
		if s.Remote() {
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtCopilot:
		if s.Remote() {
			add("type", s.Transport)
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("type", "local")
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
		add("tools", []string{"*"})
	case fmtGoose:
		add("enabled", true)
		add("name", s.Name)
		switch s.Transport {
		case "http":
			add("type", "streamable_http")
			add("uri", s.URL)
			optional("headers", s.Headers)
			// Goose fills a header's ${NAME} only from a name listed here
			if keys := gooseKeys(s.Headers, nil); len(keys) > 0 {
				add("env_keys", keys)
			}
		case "sse":
			add("type", "sse")
			add("uri", s.URL)
		default:
			// a command's variable comes through env_keys, as envs are
			// given as written
			plain, pass := codexEnv(s.Env)
			add("type", "stdio")
			add("cmd", s.Command)
			add("args", list(s.Args))
			optional("envs", plain)
			if len(pass) > 0 {
				add("env_keys", pass)
			}
		}
		add("timeout", f.callFor(s))
	case fmtPi:
		// pi-mcp-extension reads the transport from "transport",
		// pi-mcp-adapter from "httpTransport"; each ignores the other's
		if s.Remote() {
			t := "streamable-http"
			if s.Transport == "sse" {
				t = "sse"
			}
			add("transport", t)
			add("httpTransport", t)
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtPiNative:
		// "type" is optional: a url is streamable HTTP, a command stdio
		if s.Remote() {
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
		if s.about != "" {
			add("description", s.about)
		}
		if d := piDirect(s); len(d) > 0 {
			ex := map[string]any{}
			for _, n := range d {
				ex[n] = "direct"
			}
			add("toolExposure", ex)
		}
	case fmtHermes, fmtAlma:
		// Hermes' own `hermes mcp add` writes url/headers or
		// command/args/env; transport: sse is its only other transport
		// (tools/mcp_tool.py). Alma's own add writes the same keys, and
		// it reads transport "sse" alone, else tries streamable HTTP
		// first (0.4.164's out/main/index.js connectRemoteServer)
		if s.Remote() {
			add("url", s.URL)
			optional("headers", s.Headers)
			if s.Transport == "sse" {
				add("transport", "sse")
			}
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtOmp:
		if s.Remote() {
			add("type", s.Transport)
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtKimi, fmtDevin:
		// as `kimi mcp add` and `devin mcp add` write them; Kimi's
		// transport is left out for a command, as its own add leaves it
		if s.Remote() {
			add("url", s.URL)
			add("transport", s.Transport)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
			if f.Format == fmtDevin {
				add("transport", "stdio")
			}
		}
	case fmtJuggler:
		// as Juggler's own MCP settings write one: transport only for a
		// url, a command's left out as stdio is its default
		if s.Remote() {
			add("url", s.URL)
			add("transport", s.Transport)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtFx:
		// as `fx mcp add` writes one (mcp_host/config_file.zig): a
		// command's type is left out, stdio being fx's default
		if s.Remote() {
			add("type", s.Transport)
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtOpenClaw:
		// as `openclaw mcp set` takes one: a url with no transport is
		// SSE to OpenClaw, so streamable HTTP is named, and `type: "http"`
		// is an alias its doctor rewrites (docs/cli/mcp.md)
		if s.Remote() {
			add("url", s.URL)
			t := "streamable-http"
			if s.Transport == "sse" {
				t = "sse"
			}
			add("transport", t)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
		// OpenClaw gives a request a minute unless the entry says more
		// (mcp-transport-config DEFAULT_REQUEST_TIMEOUT_MS); the retired
		// timeout and connectTimeout fail the whole file (`openclaw config
		// validate`, zod-schema.mcp-server.ts)
		if t := f.callFor(s); t > 0 {
			add("requestTimeoutMs", t)
		}
	case fmtOi:
		// as docs/mcp.md shows them: command/args/env, or url/headers, no
		// type; a reference is oi's {"env": NAME} (oiRefs)
		if s.Remote() {
			add("url", s.URL)
			if len(s.Headers) > 0 {
				add("headers", oiRefs(s.Headers))
			}
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			if len(s.Env) > 0 {
				add("env", oiRefs(s.Env))
			}
		}
	case fmtKiro, fmtTrae, fmtFreehand, fmtAnte:
		// as the docs show them: command/args/env, or url/headers — no
		// type, the entry's shape saying which (kiro.dev/docs/mcp/
		// configuration); an SSE server never comes this far. FreeHand's
		// own example writes the same keys (freehand/mcp.py), and Ante's
		// docs (docs.antigma.ai, extend/mcp)
		if s.Remote() {
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtDeepTutor:
		// as DeepTutor's own settings page saves one, the type named:
		// stdio, sse or streamableHttp (services/mcp/config.py
		// MCPServerConfig); never a null, which its model refuses
		if s.Remote() {
			t := "streamableHttp"
			if s.Transport == "sse" {
				t = "sse"
			}
			add("type", t)
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("type", "stdio")
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtLiveAgent:
		// as LiveAgent's own MCP settings save one (K-brain's LiveServer,
		// internal/mcp/live.go): on, stdio or http, args, env and headers
		// left out when there are none
		add("enabled", true)
		if s.Remote() {
			add("transport", "http")
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("transport", "stdio")
			add("command", s.Command)
			if len(s.Args) > 0 {
				add("args", list(s.Args))
			}
			optional("env", s.Env)
		}
	case fmtScience:
		// as Claude Science's own save writes one (LocalMcpStore, its
		// schema's defaults filled in): the name goes first (sciencePut)
		add("command", s.Command)
		add("args", list(s.Args))
		add("env", strs(s.Env))
	case fmtPIDesktop:
		// as PI-Desktop's own save writes one (McpConfig): its label, then
		// stdio's command, args and env, or http's url and headers, each
		// left out when there is none; the id goes first (piDesktopPut)
		add("label", s.Name)
		if s.Remote() {
			add("transport", "http")
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("transport", "stdio")
			add("command", s.Command)
			if len(s.Args) > 0 {
				add("args", list(s.Args))
			}
			optional("env", s.Env)
		}
		// timeoutSeconds last, below (callKeys)
	case fmtCline:
		// as `cline mcp add` writes it; a url with no type would be SSE
		if s.Remote() {
			t := ordered{{"type", "streamableHttp"}, {"url", s.URL}}
			if s.Transport == "sse" {
				t[0].v = "sse"
			}
			if len(s.Headers) > 0 {
				t = append(t, kv{"headers", s.Headers})
			}
			add("transport", t)
		} else {
			t := ordered{{"type", "stdio"}, {"command", s.Command}, {"args", list(s.Args)}}
			if len(s.Env) > 0 {
				t = append(t, kv{"env", s.Env})
			}
			add("transport", t)
		}
	case fmtCommandCode:
		if s.Remote() {
			add("transport", "http")
			add("enabled", true)
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("transport", "stdio")
			add("enabled", true)
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtGrok:
		if s.Remote() {
			add("url", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtAntigravity:
		// Antigravity tells SSE from streamable HTTP itself; "type" only
		// lets magpie read an SSE server back as one (agy keeps the key)
		if s.Remote() {
			if s.Transport == "sse" {
				add("type", "sse")
			}
			add("serverUrl", s.URL)
			optional("headers", s.Headers)
		} else {
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", s.Env)
		}
	case fmtCodex:
		// a reference is a variable Codex reads by name: Authorization's
		// bearer token, a header whole, a variable passed on to a command
		if s.Remote() {
			plain, bearer, fromEnv := codexHeaders(s.Headers)
			add("url", s.URL)
			optional("http_headers", plain)
			if bearer != "" {
				add("bearer_token_env_var", bearer)
			}
			optional("env_http_headers", fromEnv)
		} else {
			plain, pass := codexEnv(s.Env)
			add("command", s.Command)
			add("args", list(s.Args))
			optional("env", plain)
			if len(pass) > 0 {
				add("env_vars", pass)
			}
		}
		// Codex gives a tool a minute unless its entry says more
		if t := f.callFor(s); t > 0 {
			add("tool_timeout_sec", t)
		}
	case fmtDsh:
		// a reference is a !!js expression dsh evaluates (dshRef)
		add("serverName", s.Name)
		if s.Remote() {
			add("transport", "streamable-http")
			add("url", s.URL)
			if len(s.Headers) > 0 {
				add("headers", dshRefs(s.Headers))
			}
		} else {
			add("transport", "stdio")
			add("command", s.Command)
			add("args", list(s.Args))
			if len(s.Env) > 0 {
				add("env", dshRefs(s.Env))
			}
		}
	}
	if k := f.startupKey(); k != "" && s.StartupTimeout > 0 {
		add(k, s.StartupTimeout*f.startupPer())
	}
	switch f.Format {
	case fmtCodex, fmtGoose, fmtOpenClaw:
		// written above, in the place the agent's own add puts it
	default:
		// how long the agent waits for one of the server's tools (callKeys)
		if t := f.callFor(s); t > 0 {
			add(f.callKeyName(), t)
		}
	}
	return o
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func strList(v any) []string {
	a, _ := v.([]any)
	var out []string
	for _, x := range a {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

func strMap(v any) map[string]string {
	m, _ := v.(map[string]any)
	if len(m) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, x := range m {
		out[k] = fmt.Sprint(x)
	}
	return out
}

// decode reads one of the agent's entries; false for one magpie can't read
// as a server (a Goose builtin, say).
func (f *mcpFile) decode(name string, m map[string]any) (*Server, bool) {
	s := &Server{Name: name}
	remote := func(transport, url string, headers any) {
		s.Transport, s.URL, s.Headers = transport, url, strMap(headers)
	}
	local := func(cmd string, args any, env any) {
		s.Transport, s.Command, s.Args, s.Env = "stdio", cmd, strList(args), strMap(env)
	}
	switch f.Format {
	case fmtOpenCode:
		if str(m, "type") == "remote" {
			remote("http", str(m, "url"), m["headers"])
		} else if c := strList(m["command"]); len(c) > 0 {
			local(c[0], nil, m["environment"])
			s.Args = c[1:]
		}
	case fmtGoose:
		switch str(m, "type") {
		case "stdio":
			local(str(m, "cmd"), m["args"], m["envs"])
			// a variable Goose reads by name comes back as a reference
			for _, n := range codexEnvVars(m["env_keys"]) {
				putRef(&s.Env, n, "${"+n+"}")
			}
		case "streamable_http":
			remote("http", str(m, "uri"), m["headers"])
		case "sse":
			remote("sse", str(m, "uri"), m["headers"])
		}
	case fmtAntigravity:
		// agy reads a url where there's no serverUrl too
		u := str(m, "serverUrl")
		if u == "" {
			u = str(m, "url")
		}
		if u != "" {
			t := "http"
			if str(m, "type") == "sse" {
				t = "sse"
			}
			remote(t, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtCodex:
		// the variables Codex reads by name come back as references
		ref := putRef
		if u := str(m, "url"); u != "" {
			remote("http", u, m["http_headers"])
			if b := str(m, "bearer_token_env_var"); b != "" {
				ref(&s.Headers, "Authorization", "Bearer ${"+b+"}")
			}
			for k, v := range strMap(m["env_http_headers"]) {
				ref(&s.Headers, k, "${"+v+"}")
			}
		} else {
			local(str(m, "command"), m["args"], m["env"])
			for _, n := range codexEnvVars(m["env_vars"]) {
				ref(&s.Env, n, "${"+n+"}")
			}
		}
	case fmtGemini, fmtQwen:
		// a url Qwen Code's type doesn't name is SSE, as 0.28 and 0.29 read it
		if u := str(m, "httpUrl"); u != "" {
			remote("http", u, m["headers"])
		} else if u := str(m, "url"); u != "" {
			t := "sse"
			if str(m, "type") == "http" {
				t = "http"
			}
			remote(t, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtDsh:
		// a variable read as dshRef writes it is a reference; any other
		// value dsh works out itself (!!js) isn't one magpie can hold
		headers, env := dshUnrefs(m["headers"]), dshUnrefs(m["env"])
		for _, k := range owned[fmtDsh] {
			v := m[k]
			switch k {
			case "headers":
				v = headers
			case "env":
				v = env
			}
			if hasJS(v) {
				return nil, false
			}
		}
		switch str(m, "transport") {
		case "stdio":
			local(str(m, "command"), m["args"], env)
		case "streamable-http":
			remote("http", str(m, "url"), headers)
		}
	case fmtHermes, fmtKimi, fmtDevin, fmtAlma:
		// each takes a url over a command when an entry has both
		if u := str(m, "url"); u != "" {
			t := "http"
			if str(m, "transport") == "sse" {
				t = "sse"
			}
			remote(t, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtJuggler:
		// transport, else type, decides (normalize in its config.go), and
		// the four spellings of streamable HTTP are one; an entry naming
		// neither is stdio even with a url, and one naming a kind Juggler
		// can't start is no server
		t := strings.ToLower(strings.TrimSpace(str(m, "transport")))
		if t == "" {
			t = strings.ToLower(strings.TrimSpace(str(m, "type")))
		}
		switch t {
		case "", "stdio":
			local(str(m, "command"), m["args"], m["env"])
		case "http", "streamable", "streamable-http", "streamablehttp":
			remote("http", str(m, "url"), m["headers"])
		case "sse":
			remote("sse", str(m, "url"), m["headers"])
		}
	case fmtFx:
		// as fx reads one (project_config.zig parseServerEntry): no type,
		// local or stdio is a command, whole or an array with its args, its
		// environment, else env; http and streamable-http are streamable
		// HTTP. A url with no type, or a type fx doesn't know, is no server
		_, typed := m["type"]
		switch t := str(m, "type"); {
		case t == "http" || t == "streamable-http":
			remote("http", str(m, "url"), m["headers"])
		case t == "sse":
			remote("sse", str(m, "url"), m["headers"])
		case t == "local" || t == "stdio" || !typed && m["url"] == nil:
			env := m["environment"]
			if env == nil {
				env = m["env"]
			}
			if c, ok := m["command"].([]any); ok {
				all := make([]string, 0, len(c))
				for _, v := range c {
					if w, ok := v.(string); ok {
						all = append(all, w)
					}
				}
				if len(all) == 0 || len(all) != len(c) {
					break
				}
				local(all[0], nil, env)
				s.Args = all[1:]
			} else {
				local(str(m, "command"), m["args"], env)
			}
		}
	case fmtCline:
		// the flat shape Cline's extension wrote is read too, a url with
		// no type being SSE there
		t, nested := m["transport"].(map[string]any)
		if !nested {
			t = m
		}
		ty := str(t, "type")
		if ty == "" && !nested {
			ty = str(t, "transportType")
		}
		if u := str(t, "url"); u != "" {
			tr := "sse"
			if ty == "streamableHttp" || ty == "http" {
				tr = "http"
			}
			remote(tr, u, t["headers"])
		} else {
			local(str(t, "command"), t["args"], t["env"])
		}
	case fmtCommandCode:
		// Command Code reads type for transport too, and speaks
		// streamable HTTP to any url
		t := str(m, "transport")
		if t == "" {
			t = str(m, "type")
		}
		if u := str(m, "url"); u != "" && (t != "stdio" || str(m, "command") == "") {
			tr := "http"
			if t == "sse" {
				tr = "sse"
			}
			remote(tr, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtPi, fmtPiNative:
		// an entry moved from mcp-adapter.json keeps its httpTransport, so
		// an SSE server still reads as one, which Pi's own can't reach
		if u := str(m, "url"); u != "" {
			t := "http"
			if str(m, "type") == "sse" || str(m, "transport") == "sse" || str(m, "httpTransport") == "sse" {
				t = "sse"
			}
			remote(t, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
		// the hub entry's description is magpie's; any other is the user's
		if f.Format == fmtPiNative && name == HubEntry {
			s.about = str(m, "description")
		}
	case fmtOi:
		// a reference comes back as ${NAME}; an entry with a keychain
		// item is the user's own, which magpie can't hold
		headers, okh := oiUnrefs(m["headers"])
		env, oke := oiUnrefs(m["env"])
		if !okh || !oke {
			return nil, false
		}
		if u := str(m, "url"); u != "" {
			remote("http", u, headers)
		} else {
			local(str(m, "command"), m["args"], env)
		}
	case fmtKiro, fmtTrae, fmtFreehand, fmtAnte:
		// a url is streamable HTTP: the docs give no way to name SSE
		// (kiro.dev/docs/mcp/configuration), so no transport in the entry
		// is read as one; FreeHand speaks streamable HTTP to a url too
		// (freehand/mcp.py), and so does Ante, which ignores a type or
		// transport (docs.antigma.ai, extend/mcp)
		if u := str(m, "url"); u != "" {
			remote("http", u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtDeepTutor:
		// the type DeepTutor works out (MCPServerConfig.resolved_type): the
		// one named, else a command is stdio and a url SSE when it ends in
		// /sse, streamable HTTP otherwise
		t, u, c := str(m, "type"), strings.TrimSpace(str(m, "url")), strings.TrimSpace(str(m, "command"))
		if t == "" {
			switch {
			case c != "":
				t = "stdio"
			case strings.HasSuffix(strings.TrimRight(u, "/"), "/sse"):
				t = "sse"
			case u != "":
				t = "streamableHttp"
			}
		}
		switch t {
		case "stdio":
			local(c, m["args"], m["env"])
		case "sse":
			remote("sse", u, m["headers"])
		case "streamableHttp":
			remote("http", u, m["headers"])
		}
	case fmtOpenClaw:
		// streamable HTTP when the transport (or the type alias `openclaw
		// mcp set` also takes) says so, else SSE: a url with no transport
		// is SSE to OpenClaw (mcp-config-normalize.ts)
		if u := str(m, "url"); u != "" {
			named := str(m, "transport")
			if named == "" {
				named = str(m, "type")
			}
			t := "sse"
			if n := strings.ToLower(strings.TrimSpace(named)); n == "streamable-http" || n == "http" {
				t = "http"
			}
			remote(t, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtLiveAgent:
		// K-brain's transport, or a url's or a command's when there is
		// none (normalizeLiveSettings); its http is streamable HTTP alone
		switch t := strings.ToLower(strings.TrimSpace(str(m, "transport"))); {
		case t == "http" || t == "" && str(m, "url") != "":
			remote("http", str(m, "url"), m["headers"])
		case t == "stdio" || t == "":
			local(str(m, "command"), m["args"], m["env"])
		}
	case fmtScience:
		// a command alone (iCn)
		local(str(m, "command"), m["args"], m["env"])
	case fmtPIDesktop:
		// its two transports, by name (createEntry); another is none it
		// connects to
		switch str(m, "transport") {
		case "http":
			remote("http", str(m, "url"), m["headers"])
		case "stdio":
			local(str(m, "command"), m["args"], m["env"])
		}
	default: // Claude Code, Cursor, Copilot, Crush, ZCode, omp, Grok, Zed
		t := str(m, "type")
		if u := str(m, "url"); u != "" {
			if t != "sse" {
				t = "http"
			}
			remote(t, u, m["headers"])
		} else {
			local(str(m, "command"), m["args"], m["env"])
		}
	}
	if len(s.Args) == 0 {
		s.Args = nil
	}
	r := f.refsOf()
	s.Headers, s.Env = mapFrom(r.headers, s.Headers), mapFrom(r.env, s.Env)
	if s.Transport == "" || (s.Transport == "stdio" && s.Command == "") || (s.Remote() && s.URL == "") {
		return nil, false
	}
	return s, true
}

// entries is every entry under the servers' key, as the file has it: a
// copy of what was parsed when the file last changed. Codex's config.toml
// holds a [projects."<dir>"] table for every folder Codex was ever opened
// in, ten thousand of them for some, and go-toml checks each table's name
// against every one before it, so a parse of such a file was ~0.2s of CPU,
// paid by every visit to the Library (#1665).
func (f *mcpFile) entries() (map[string]map[string]any, error) {
	if f.Format == fmtDsh {
		return dshEntries(f.Path)
	}
	if f.Format == fmtLiveAgent {
		return liveAgentEntries(f.Path)
	}
	if f.Format == fmtScience {
		return scienceEntries(f.Path)
	}
	if f.Format == fmtPIDesktop {
		return piDesktopEntries(f.Path)
	}
	kind := fmt.Sprintf("mcp entries %d %s", f.Format, f.key())
	es, err := filememo.Read(kind, f.Path, f.parseEntries)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(es))
	for name, m := range es {
		out[name] = cloneAny(m).(map[string]any)
	}
	return out, nil
}

// entriesParsed counts parseEntries, for a test to see a file parsed once.
var entriesParsed atomic.Int64

// parseEntries is entries of the file's bytes.
func (f *mcpFile) parseEntries(raw []byte) (map[string]map[string]any, error) {
	entriesParsed.Add(1)
	out := map[string]map[string]any{}
	raw = edit.TrimBOM(raw)
	if len(bytes.TrimSpace(raw)) == 0 {
		return out, nil
	}
	var doc map[string]any
	var err error
	switch f.Format {
	case fmtCodex, fmtGrok:
		// only the servers' tables are read: not Codex's thousands of projects
		err = edit.UnmarshalTOML(edit.TOMLWithout(raw, "projects"), &doc)
	case fmtGoose, fmtHermes:
		err = yaml.Unmarshal(raw, &doc)
	default:
		err = json.Unmarshal(jsonc.ToJSON(raw), &doc)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Path, err)
	}
	// the key can be a path: ZCode keeps them in mcp.servers
	var all map[string]any = doc
	for _, k := range strings.Split(f.key(), ".") {
		all, _ = all[k].(map[string]any)
	}
	v2 := openCodeServers(f.Format, all)
	for name, v := range all {
		if m, ok := v.(map[string]any); ok && (v2 == nil || name != "servers") {
			out[name] = m
		}
	}
	// OpenCode 2's own entries win a name over a V1 one, as OpenCode
	// reads them
	for name, v := range v2 {
		if m, ok := v.(map[string]any); ok {
			out[name] = m
		}
	}
	return out, nil
}

// openCodeServers is OpenCode 2's mcp.servers, where its native config and
// its own `opencode mcp add` keep the servers ("Configure MCP servers under
// `mcp.servers`", opencode 2.0.25), or nil. OpenCode 2 reads the V1 shape,
// mcp.<name>, beside it, so one file can hold both, and "servers" there is
// that object, not a server called servers: one with a type, command or
// url of its own is a V1 server by that name.
func openCodeServers(format mcpFormat, mcp map[string]any) map[string]any {
	if format != fmtOpenCode {
		return nil
	}
	m, ok := mcp["servers"].(map[string]any)
	if !ok {
		return nil
	}
	for _, k := range []string{"type", "command", "url"} {
		if _, own := m[k]; own {
			return nil
		}
	}
	return m
}

// openCodeLayout is what the OpenCode file at path holds under mcp: the
// names of its V1 entries (mcp.<name>), those of OpenCode 2's own
// (mcp.servers.<name>), and whether it has mcp.servers at all.
func openCodeLayout(path string) (v1, v2 map[string]bool, native bool, err error) {
	raw, err := edit.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	raw = edit.TrimBOM(raw)
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, false, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(jsonc.ToJSON(raw), &doc); err != nil {
		return nil, nil, false, fmt.Errorf("%s: %w", path, err)
	}
	all, _ := doc["mcp"].(map[string]any)
	servers := openCodeServers(fmtOpenCode, all)
	v1, v2 = map[string]bool{}, map[string]bool{}
	for name, v := range all {
		if _, ok := v.(map[string]any); ok && (servers == nil || name != "servers") {
			v1[name] = true
		}
	}
	for name, v := range servers {
		if _, ok := v.(map[string]any); ok {
			v2[name] = true
		}
	}
	return v1, v2, servers != nil, nil
}

// openCodePath is the key path of the server's entry in the OpenCode file:
// OpenCode 2's mcp.servers.<name> once the file keeps its servers there
// (the entry there already, or a new one), else mcp.<name>.
func (f *mcpFile) openCodePath(name string) (string, bool, error) {
	v1, v2, native, err := openCodeLayout(f.Path)
	if err != nil {
		return "", false, err
	}
	if native && (v2[name] || !v1[name]) {
		return "mcp.servers." + name, true, nil
	}
	return "mcp." + name, false, nil
}

// cloneAny is a deep copy of a parsed value, so a caller can change what
// entries gives without changing what the next one gets.
func cloneAny(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = cloneAny(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = cloneAny(x)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(t))
		for i, x := range t {
			out[i] = cloneAny(x).(map[string]any)
		}
		return out
	}
	return v
}

// read is every server in the file, magpie's or not, by name.
func (f *mcpFile) read() (map[string]*Server, error) {
	es, err := f.entries()
	out := map[string]*Server{}
	for name, m := range es {
		if s, ok := f.decode(name, m); ok {
			out[name] = s
		}
	}
	if (f.Format == fmtPi || f.Format == fmtPiNative || f.Format == fmtDesktop || f.Format == fmtClaude) && err == nil {
		// Pi's (or Desktop's, or Orca's Claude Code accounts') other files,
		// the one magpie writes first winning a name
		for _, p := range append(slices.Clone(f.Also), f.Extra...) {
			more, _ := (&mcpFile{Path: p, Format: f.Format}).read()
			for name, s := range more {
				if out[name] == nil {
					out[name] = s
				}
			}
		}
	}
	return out, err
}

// also is the file of each of Also, for formats written file by file.
func (f *mcpFile) also() []*mcpFile {
	if f.Format != fmtPi && f.Format != fmtDesktop && f.Format != fmtClaude {
		return nil
	}
	var out []*mcpFile
	for _, p := range f.Also {
		// a Claude Code account's .claude.json (Orca's), saved under its
		// own lock like the user's
		out = append(out, &mcpFile{Path: p, Format: f.Format, locked: f.Format == fmtClaude})
	}
	return out
}

// has says whether every file of Also has the server as it is.
func (f *mcpFile) has(s *Server) bool {
	for _, a := range f.also() {
		es, err := a.entries()
		if err != nil {
			continue
		}
		cur, ok := a.current(s.Name, es[s.Name], s)
		if es[s.Name] == nil || !ok || !cur.same(s) {
			return false
		}
	}
	return true
}

// holds says whether any file of Also has an entry by that name.
func (f *mcpFile) holds(name string) bool {
	for _, a := range f.also() {
		if es, err := a.entries(); err == nil && es[name] != nil {
			return true
		}
	}
	return false
}

// owned are the keys of an entry that say what the server is: magpie
// writes them. An entry's other keys — a timeout, the tools it may call,
// a note — are the user's, and kept when magpie writes the server again.
var owned = map[mcpFormat][]string{
	fmtClaude:   {"type", "url", "headers", "command", "args", "env"},
	fmtCrush:    {"type", "url", "headers", "command", "args", "env"},
	fmtGemini:   {"type", "httpUrl", "url", "headers", "command", "args", "env"},
	fmtQwen:     {"type", "httpUrl", "url", "headers", "command", "args", "env"},
	fmtOpenCode: {"type", "url", "headers", "command", "environment", "enabled"},
	fmtCursor:   {"type", "url", "headers", "command", "args", "env"},
	fmtCopilot:  {"type", "url", "headers", "command", "args", "env"},
	fmtGoose:    {"enabled", "name", "type", "uri", "headers", "cmd", "args", "envs"},
	// and bearer_token_env_var, env_http_headers or env_vars while the
	// server references a variable there (mine)
	fmtCodex:   {"url", "http_headers", "command", "args", "env"},
	fmtDesktop: {"url", "headers", "command", "args", "env"},
	fmtPi:      {"transport", "httpTransport", "url", "headers", "command", "args", "env"},
	// the adapter's transport keys too, dropped when magpie writes the
	// entry again
	fmtPiNative: {"type", "transport", "httpTransport", "url", "headers", "command", "args", "env"},
	fmtZCode:    {"type", "url", "headers", "command", "args", "env"},
	fmtDsh:      {"serverName", "transport", "url", "headers", "command", "args", "env"},
	// enabled, tools, sampling, auth… are the user's, and a timeout
	// magpie didn't write (callKeys)
	fmtHermes: {"transport", "url", "headers", "command", "args", "env"},
	fmtAlma:   {"transport", "url", "headers", "command", "args", "env"},
	fmtOmp:    {"type", "url", "headers", "command", "args", "env"},
	fmtKimi:   {"transport", "type", "url", "headers", "command", "args", "env"},
	fmtDevin:  {"transport", "type", "url", "headers", "command", "args", "env"},
	// enabled, tools, defaultArguments, autoApprove and lazyTools are the
	// user's, set in Juggler's MCP settings
	fmtJuggler: {"transport", "type", "url", "headers", "command", "args", "env"},
	// enabled, shared, required, restart_limit, oauth, header_env,
	// bearer_token_env and a timeout magpie didn't write are the user's;
	// environment goes, as fx would read it over magpie's env
	fmtFx: {"type", "url", "headers", "command", "args", "env", "environment"},
	// enabled, startup_timeout_sec and a tool_timeout_sec magpie didn't
	// write (callKeys) are the user's
	fmtGrok: {"type", "url", "headers", "command", "args", "env"},
	// the flat shape's keys go when magpie writes the entry again
	fmtCline:       {"transport", "type", "transportType", "url", "headers", "command", "args", "cwd", "env"},
	fmtCommandCode: {"transport", "type", "url", "headers", "command", "args", "env"},
	// enabled, remote, oauth and a timeout magpie didn't write
	// (callKeys) are the user's
	fmtZed: {"url", "headers", "command", "args", "env"},
	// disabled, autoApprove, disabledTools and oauth are the user's; a
	// transport names nothing Kiro reads
	fmtKiro: {"transport", "url", "headers", "command", "args", "env"},
	// cwd, oauth, disabled and fromGalleryId are the user's (TRAE CN's
	// own entries); a transport names nothing TRAE CN reads
	fmtTrae: {"transport", "url", "headers", "command", "args", "env"},
	// FreeHand reads neither a type nor a transport: the entry's shape
	// says which, and a url is streamable HTTP (freehand/mcp.py)
	fmtFreehand: {"url", "headers", "command", "args", "env"},
	// enabled_tools and a timeout magpie didn't write (callKeys) are the
	// user's; Ante ignores a type or transport, and its v0.4 notes say to
	// remove them (docs.antigma.ai, start/update)
	fmtAnte: {"type", "transport", "url", "headers", "command", "args", "env"},
	// description and oauth are the user's; a type or transport names
	// only SSE to oi, which it refuses
	fmtOi: {"type", "transport", "url", "headers", "command", "args", "env"},
	// cwd, enabled, enabled_tools, disabled_tools, auth, catalog_entry,
	// allow_private_network and a tool_timeout magpie didn't write are
	// the user's, set in DeepTutor's settings
	fmtDeepTutor: {"type", "url", "headers", "command", "args", "env"},
	// enabled, and the id's description, docsUrl, cwd, timeoutMs,
	// workspaceRoots, policy and auth, are the user's
	fmtLiveAgent: {"transport", "url", "headers", "command", "args", "env"},
	// the label, description and a timeoutSeconds magpie didn't write
	// (callKeys) are the user's
	fmtPIDesktop: {"transport", "url", "headers", "command", "args", "env"},
	// a description, origin and the rest of what its own add records
	// are the user's
	fmtScience: {"command", "args", "env"},
	// enabled, cwd, the timeouts, auth, oauth, toolFilter, sslVerify and
	// the client certificate are the user's; a type is the alias OpenClaw
	// rewrites to transport
	fmtOpenClaw: {"transport", "type", "url", "headers", "command", "args", "env"},

	// a url agy read in place of serverUrl goes when magpie writes one
	fmtAntigravity: {"type", "serverUrl", "url", "headers", "command", "args", "env"},
}

// mine are the keys of the entry magpie writes for s. The keys of Codex's
// and Goose's that name a variable are magpie's only while s references
// one there (refKeys): an env_vars or env_keys the user gave a server
// whose library entry has none stays theirs.
func (f *mcpFile) mine(s *Server) []string {
	own := owned[f.Format]
	if f.Format == fmtPiNative && s.Name == HubEntry {
		own = append(slices.Clone(own), "description")
	}
	if extra := f.refKeys(s); len(extra) > 0 {
		return append(slices.Clone(own), extra...)
	}
	return own
}

// current is the agent's entry read as the server, for comparing with s:
// what decode reads, but for the variables a Codex or Goose entry names in
// keys that are the user's rather than magpie's (mine).
func (f *mcpFile) current(name string, m map[string]any, s *Server) (*Server, bool) {
	cur, ok := f.decode(name, m)
	if !ok || cur == nil || len(f.refKeys(s)) > 0 {
		return cur, ok
	}
	keep := func(got map[string]string, key string) map[string]string {
		plain, _ := m[key].(map[string]any)
		for k := range got {
			if _, set := plain[k]; !set {
				delete(got, k)
			}
		}
		if len(got) == 0 {
			return nil
		}
		return got
	}
	switch f.Format {
	case fmtCodex:
		if cur.Remote() {
			cur.Headers = keep(cur.Headers, "http_headers")
		} else {
			cur.Env = keep(cur.Env, "env")
		}
	case fmtGoose:
		if !cur.Remote() {
			cur.Env = keep(cur.Env, "envs")
		}
	}
	return cur, true
}

// merged is the entry magpie writes, with what the user added to the old
// one kept; a default magpie gives (Copilot's tools, Goose's timeout)
// yields to the user's.
func (f *mcpFile) merged(s *Server, old map[string]any) ordered {
	o := f.encode(s)
	mine := f.mine(s)
	// A startup timeout is magpie's unless the user wrote one; Codex's
	// _ms also wins over a _sec magpie would otherwise add.
	if k := f.startupKey(); k != "" {
		if f.startupTheirs(s, old) {
			o = slices.DeleteFunc(o, func(e kv) bool { return e.k == k })
		} else {
			mine = append(slices.Clone(mine), k)
		}
	}
	// the tool timeout is magpie's unless the user wrote one
	// (callTheirs), kept as it is
	if k, ok := f.callKey(); ok {
		if f.callTheirs(s, old) {
			o = slices.DeleteFunc(o, func(e kv) bool { return e.k == k.key })
		} else {
			mine = append(slices.Clone(mine), k.key)
		}
	}
	// an exposure of the user's says how the server's tools reach Pi's
	// model, each of them
	if f.Format == fmtPiNative && old != nil {
		if _, ok := old["exposure"]; ok {
			o = slices.DeleteFunc(o, func(e kv) bool { return e.k == "toolExposure" })
		}
	}
	// a toolExposure magpie wrote before its tools changed is magpie's, and
	// goes when none is left to declare
	ownExposure := f.Format == fmtPiNative && old != nil && piDirectBefore(s, old)
	for i, e := range o {
		if v, ok := old[e.k]; ok && !slices.Contains(mine, e.k) && !(ownExposure && e.k == "toolExposure") {
			o[i].v = v
		}
		// Codex's env_vars as the user wrote them ({ name, source }), or
		// Goose's env_keys in their order, while they name the same
		// variables
		if v, ok := old[e.k]; ok && (f.Format == fmtCodex && e.k == "env_vars" || f.Format == fmtGoose && e.k == "env_keys") {
			if want, _ := e.v.([]string); slices.Equal(slices.Sorted(slices.Values(codexEnvVars(v))), want) {
				o[i].v = v
			}
		}
	}
	keys := slices.Sorted(maps.Keys(old))
	var refused []string
	if f.Format == fmtCodex {
		refused = codexRefused(s)
	}
	for _, k := range keys {
		if slices.Contains(mine, k) || slices.ContainsFunc(o, func(e kv) bool { return e.k == k }) || slices.Contains(refused, k) || ownExposure && k == "toolExposure" {
			continue
		}
		o = append(o, kv{k, old[k]})
	}
	return o
}

// codexRefused are the keys of the other transport, which Codex refuses
// in an entry of s's: a command's beside a URL, a URL's beside a command.
// Codex then won't load its config at all ("env_vars is not supported for
// streamable_http"), so such a key, left from when the server was the
// other kind, goes when magpie writes the entry; the user's keys of s's
// own transport stay (codex-rs/config/src/mcp_types.rs, TryFrom
// RawMcpServerConfig). bearer_token, which Codex refuses for both, is the
// user's to take out.
func codexRefused(s *Server) []string {
	if s.Remote() {
		return []string{"args", "env", "env_vars", "cwd"}
	}
	return []string{"url", "bearer_token_env_var", "http_headers", "env_http_headers", "http_headers_helper", "oauth", "oauth_resource", "auth"}
}

// put writes the server into the file, in place of one by its name.
func (f *mcpFile) put(s *Server, old map[string]any) error {
	return f.putEntry(s, f.merged(s, old))
}

// putEntry writes the entry o for the server into the file.
func (f *mcpFile) putEntry(s *Server, o ordered) error {
	switch f.Format {
	case fmtCodex, fmtGrok:
		return putCodex(f.Path, s.Name, o)
	case fmtGoose:
		m := map[string]any{}
		for _, e := range o {
			m[e.k] = e.v
		}
		return edit.SetYAML(f.Path, edit.KV{Path: "extensions." + s.Name, Value: m})
	case fmtHermes:
		// in its order, beside the user's other settings and comments
		return edit.SetYAML(f.Path, edit.KV{Path: f.key() + "." + s.Name, Value: o})
	case fmtDsh:
		for _, p := range f.files() {
			if err := dshPut(p, s.Name, o); err != nil {
				return err
			}
		}
		return nil
	case fmtLiveAgent:
		return liveAgentPut(f.Path, s.Name, o)
	case fmtScience:
		return sciencePut(f.Path, s.Name, o)
	case fmtPIDesktop:
		return piDesktopPut(f.Path, s.Name, o)
	case fmtJuggler, fmtFx:
		// Juggler keeps its mcp.json, with its headers' tokens and env's
		// secrets, owner-only (writePrivateFile in cmd/juggler/mcp), and fx
		// its own (config_file.zig replaceProfile): one
		// magpie makes is so too from its first byte (the write keeps an
		// existing file's mode), and one there keeps its own
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
			return err
		}
		if err := appdir.WriteNew(f.Path, []byte("{}\n")); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return f.putJSON(s, o)
}

// putJSON writes the entry o for the server into a JSON file.
func (f *mcpFile) putJSON(s *Server, o ordered) error {
	// Claude Code saves the file under its own lock: read and written
	// back under it, or a save of its own between the two is lost (#4747)
	release, err := f.claudeLock()
	if err != nil {
		return err
	}
	defer release()
	// Pi's files, or Desktop's, all of them or none
	return edit.Atomically(func() error {
		for _, a := range f.also() {
			es, err := a.entries()
			if err != nil {
				return err
			}
			if err := a.put(s, es[s.Name]); err != nil {
				return err
			}
		}
		key := f.key() + "." + s.Name
		if f.Format == fmtOpenCode {
			p, native, err := f.openCodePath(s.Name)
			if err != nil {
				return err
			}
			// OpenCode 2's servers have no enabled: on unless disabled,
			// which is the user's to set
			if key = p; native {
				o = slices.DeleteFunc(slices.Clone(o), func(e kv) bool { return e.k == "enabled" })
			}
		}
		return edit.SetJSON(f.Path, edit.KV{Path: key, Value: o})
	}, f.files()...)
}

// del takes the server by that name out of the file.
func (f *mcpFile) del(name string) error {
	switch f.Format {
	case fmtDsh:
		for _, p := range f.files() {
			if err := dshDel(p, name); err != nil {
				return err
			}
		}
		return nil
	case fmtCodex, fmtGrok:
		return delCodex(f.Path, name, true)
	case fmtLiveAgent:
		return liveAgentDel(f.Path, name)
	case fmtScience:
		return scienceDel(f.Path, name)
	case fmtPIDesktop:
		return piDesktopDel(f.Path, name)
	case fmtGoose:
		return edit.DelYAML(f.Path, "extensions."+name)
	case fmtHermes:
		return edit.DelYAML(f.Path, f.key()+"."+name)
	}
	// Claude Code saves the file under its own lock: read and written
	// back under it, or a save of its own between the two is lost (#4747)
	release, err := f.claudeLock()
	if err != nil {
		return err
	}
	defer release()
	return edit.Atomically(func() error {
		for _, a := range f.also() {
			if err := a.del(name); err != nil {
				return err
			}
		}
		if f.Format == fmtOpenCode {
			// from wherever OpenCode reads it: mcp.<name>, OpenCode 2's
			// mcp.servers.<name>, or both, and never mcp.servers itself
			v1, v2, _, err := openCodeLayout(f.Path)
			if err != nil {
				return err
			}
			var paths []string
			if v1[name] {
				paths = append(paths, "mcp."+name)
			}
			if v2[name] {
				paths = append(paths, "mcp.servers."+name)
			}
			return edit.DelJSON(f.Path, paths...)
		}
		return edit.DelJSON(f.Path, f.key()+"."+name)
	}, f.files()...)
}

// claudeLock takes the lock Claude Code saves its .claude.json under,
// when the file f writes is that one (claudeJSON): held while it is read
// and written back, or a save of its own between the two is lost
// (#4747); the same for an Orca account's (locked). No other file of the
// library's has a lock of Claude Code's to take, and a distro's copy
// isn't this machine's file: the Claude Code there saves under a lock in
// the distro's own files.
func (f *mcpFile) claudeLock() (func(), error) {
	if f.Format != fmtClaude || !f.locked && filepath.Clean(f.Path) != filepath.Clean(claudeJSON()) {
		return func() {}, nil
	}
	return claudelock.Config(f.Path)
}

// ---- Codex's TOML ---------------------------------------------------------

// delCodex takes out the server's table and the tables under it ([…env]),
// or only those under it, which putCodex writes inline instead.
// Include child array tables (such as env_vars), which would otherwise
// implicitly recreate the removed server.
// Each is one edit of the file: a step that fails puts it back as it was.
func delCodex(path, name string, self bool) error {
	return edit.Atomically(func() error {
		table := "mcp_servers." + name
		if err := edit.SetTOMLTables(path, []string{table + "."}, nil); err != nil {
			return err
		}
		if !self {
			return nil
		}
		return edit.DelTOMLTable(path, table)
	}, path)
}

func putCodex(path, name string, o ordered) error {
	return edit.Atomically(func() error {
		if err := delCodex(path, name, false); err != nil {
			return err
		}
		var kvs []edit.KV
		for _, e := range o {
			kvs = append(kvs, edit.KV{Path: tomlKey(e.k), Value: edit.Raw(tomlValue(e.v))})
		}
		return edit.SetTOMLTable(path, "mcp_servers."+name, kvs...)
	}, path)
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func tomlKey(k string) string {
	if k == "" {
		return `""`
	}
	for _, r := range k {
		if !(r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return tomlString(k)
		}
	}
	return k
}

func tomlValue(v any) string {
	switch x := v.(type) {
	case string:
		return tomlString(x)
	case bool, int, int64:
		return fmt.Sprint(x)
	case float64:
		return tomlFloat(x)
	case time.Time:
		return x.Format(time.RFC3339Nano)
	case toml.LocalDate, toml.LocalTime, toml.LocalDateTime:
		return fmt.Sprint(x)
	case []string:
		parts := make([]string, len(x))
		for i, s := range x {
			parts[i] = tomlString(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(x))
		for i, s := range x {
			parts[i] = tomlValue(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]string:
		m := map[string]any{}
		for k, s := range x {
			m[k] = s
		}
		return tomlValue(m)
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = tomlKey(k) + " = " + tomlValue(x[k])
		}
		if len(parts) == 0 {
			return "{}"
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return tomlString(fmt.Sprint(v))
}

// tomlFloat writes a float as one, so a user's tool_timeout_sec = 120.0
// stays a float and doesn't come back as an integer.
func tomlFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// ---- found in agents ------------------------------------------------------

// Found is a server an agent has that the library doesn't: the agents
// that have it as it is, and those that have another by that name.
type Found struct {
	Server *Server  `json:"server"`
	Others []string `json:"others,omitempty"`
	Icon   string   `json:"icon,omitempty"`
	// Own: the agent's app puts it there itself, each time it starts
	// (Codex's node_repl and cua_repl): it isn't one to bring in, and
	// taking it out doesn't last.
	Own bool `json:"own,omitempty"`
	// different are the Others' servers, each with its agent, for the
	// check (ScanFoundServer): the row is all there is of them
	different []*Server
}

// appOwned is whether a server runs from inside the agent's own app
// install — its Mac app bundle, its Microsoft Store app, the Codex app's
// runtimes — as the servers an agent's app writes into its config itself
// do. Another app's server in the agent's config (Netcatty's, #2635) is
// one the user added there: it is brought in like any other.
func appOwned(s *Server, a *agent.Agent) bool {
	if s.Remote() || a == nil {
		return false
	}
	return inAgentApp(s.Command, a.ID, a.Name)
}

// inAgentApp is whether path is inside the app install of the agent of
// this id and name: its Mac app bundle, its Microsoft Store app, the Codex
// app's runtimes.
func inAgentApp(path, id, name string) bool {
	cmd := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	if id == "codex" && (strings.Contains(cmd, "/cua_node/") || strings.Contains(cmd, "/openai/codex/runtimes/")) {
		return true
	}
	names := []string{strings.ToLower(id), strings.ToLower(name)}
	if id, _, ok := strings.Cut(names[0], "-"); ok {
		names = append(names, id)
	}
	if n, _, ok := strings.Cut(names[1], " "); ok {
		names = append(names, n)
	}
	segs := strings.Split(cmd, "/")
	for i, seg := range segs {
		// an app is a bundle (Codex.app) or a Store package
		// (WindowsApps/OpenAI.Codex_1.0_x64) the command is inside
		app := strings.HasSuffix(seg, ".app") && i+1 < len(segs) && segs[i+1] == "contents"
		app = app || (i > 0 && segs[i-1] == "windowsapps" && i+1 < len(segs))
		if !app {
			continue
		}
		for _, n := range names {
			if n != "" && strings.Contains(seg, n) {
				return true
			}
		}
	}
	return false
}

func foundServers(l *Library) []Found { return foundServersOf(l, Targets()) }

// foundServersOf is foundServers among these agents.
func foundServersOf(l *Library, targets []*Target) []Found {
	byName := map[string]*Found{}
	var names []string
	for _, t := range targets {
		if t.MCP == nil {
			continue
		}
		have, err := t.MCP.read()
		if err != nil {
			continue
		}
		mine := l.applied(t.Agent.ID).MCP
		for name, s := range have {
			if slices.Contains(mine, name) || l.server(name) != nil || !nameRe.MatchString(name) {
				continue
			}
			f := byName[name]
			switch {
			case f == nil:
				s.Agents = []string{t.Agent.ID}
				byName[name] = &Found{Server: s, Own: appOwned(s, t.Agent)}
				names = append(names, name)
			case f.Server.same(s):
				f.Server.Agents = append(f.Server.Agents, t.Agent.ID)
			default:
				f.Others = append(f.Others, t.Agent.ID)
				s.Agents = []string{t.Agent.ID}
				f.different = append(f.different, s)
			}
		}
	}
	sort.Strings(names)
	out := []Found{}
	for _, n := range names {
		out = append(out, *byName[n])
	}
	return out
}
