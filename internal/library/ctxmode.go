package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
)

// context-mode (github.com/mksglu/context-mode, KwenSiu on X) keeps the
// output of an agent's tools out of its context: a sandbox runs the tool
// and only what the agent asks about comes back. It sits beside RTK and
// billion-context in the Library. magpie gives it to an agent the way
// context-mode's own docs install it there (docs/install/<agent>.md at
// 2.2.7; ADR-0023 makes the agent's own command the install route), and
// takes it away with that agent's own uninstall, so switching one agent
// touches no other:
//
//   - Claude Code: `claude plugin marketplace add mksglu/context-mode`,
//     `claude plugin install context-mode@context-mode`; off: `claude
//     plugin uninstall context-mode@context-mode`;
//   - Codex: `codex plugin marketplace add mksglu/context-mode`, `codex
//     plugin add context-mode@context-mode`; off: `codex plugin remove`;
//   - Gemini CLI: `gemini extensions install
//     https://github.com/mksglu/context-mode --consent`; off: `gemini
//     extensions uninstall context-mode`;
//   - Qwen Code: `qwen extensions install
//     https://github.com/mksglu/context-mode:context-mode --consent`; off:
//     `qwen extensions uninstall context-mode`;
//   - ZCode: `zcode plugins marketplace add mksglu/context-mode`, `zcode
//     plugins install context-mode@context-mode`; off: `zcode plugins
//     uninstall`;
//   - OpenCode: `opencode plugin add context-mode` (2.x; 1.19's is
//     `opencode plugin context-mode --global`); off: `opencode plugin
//     remove context-mode` (1.19 has none: the bare entry it added to
//     opencode.json's plugin list is taken out);
//   - Pi: `pi install npm:context-mode`, as the Pi packages tab does;
//   - omp: `omp plugin install context-mode`, as the omp plugins tab does.
//
// `context-mode setup --remove` is never run: it doesn't keep to
// --agents, and puts back every file any setup run touched, byte for byte,
// for every agent at once (src/setup/engine.ts runRemove), which would undo
// what magpie and the user changed in those files since. Copilot CLI, Kiro
// and VS Code have only setup's route, so they aren't offered here.
//
// An agent here by its folder whose command isn't (Claude Desktop's Code
// tab, an editor's extension: ~/.claude with no claude CLI) is switched
// with a Claude Code magpie downloads for it, as the Claude sign-in does
// (claudecode.Install): Claude Code keeps plugins in its folder
// (plugins/installed_plugins.json, settings.json's enabledPlugins), and
// the desktop app's Code tab and the editors' extensions run on that
// folder (Anthropic's docs: Desktop and the CLI read the same
// configuration; a plugin in the Code tab itself not tried). Another agent without its command, and one in WSL, is listed
// with why it can't take it from here, never left out: a page that said
// none of the user's agents could take it hid Claude Code on Windows
// (jtbbtnt54249 on X) while billion-context's listed it.
//
// Each route runs context-mode's server and hooks with node, which must be
// CtxModeNode or newer: with an older one the server refuses to start
// (NODE_TOO_OLD), so nothing is switched on until one here is new enough.
// Where that isn't the one a terminal runs, the agent is pointed at it
// (ctxmode_node.go).

// CtxModeNode is the oldest node context-mode runs on (its NODE_MIN).
const CtxModeNode = "24.15.0"

// CtxModeURL is context-mode's page.
const CtxModeURL = "https://github.com/mksglu/context-mode"

const (
	ctxPlugin = "context-mode@context-mode" // name@marketplace, to claude, codex and zcode
	ctxMarket = "mksglu/context-mode"
	ctxName   = "context-mode"
	ctxPiPkg  = "npm:context-mode"
)

// CtxModeView is context-mode for each agent here that can have it.
type CtxModeView struct {
	// Node is the version of the node context-mode runs on (ctxNode), ""
	// when there is none
	Node    string `json:"node,omitempty"`
	NodeMin string `json:"nodeMin"`
	// NodeOK: Node is NodeMin or newer
	NodeOK bool `json:"nodeOK"`
	// Nodes are those found here, the terminal's first, when none will do
	Nodes  []CtxModeNodeAt `json:"nodes,omitempty"`
	URL    string          `json:"url"`
	Agents []CtxModeAgent  `json:"agents"`
	// Restart are the agents just switched, to restart
	Restart []string `json:"restart,omitempty"`
	// Backup is where the files a switch could change were kept first
	Backup string `json:"backup,omitempty"`
	// Latest is npm's latest context-mode, when an agent has it on and it
	// could be read (CheckLatest)
	Latest string `json:"latest,omitempty"`
	// Stats are what context-mode kept out, from its own record
	// (ctxmode_stats.go); StatsErr says why they can't be read, when they
	// are unknown
	Stats    *CtxModeStats `json:"stats,omitempty"`
	StatsErr string        `json:"statsErr,omitempty"`
}

// CtxModeAgent is one agent: whether it has context-mode on.
type CtxModeAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	On   bool   `json:"on"`
	// Err says why magpie can't tell whether it has it: it isn't switched
	// from here until it can
	Err string `json:"err,omitempty"`
	// WSL is the distro of an agent in WSL, which runs the distro's node
	// and commands: listed, not switched from here
	WSL string `json:"wsl,omitempty"`
	// NoCLI: the agent's folder is here and the command context-mode is
	// installed with isn't: listed, not switched until it is
	NoCLI bool `json:"noCLI,omitempty"`
	// Get: Claude Code with no claude command here; switching it on
	// downloads Anthropic's build for magpie first (ctxGetClaude)
	Get bool `json:"get,omitempty"`
	// OldNode is the version of the terminal's Node.js where the agent
	// runs context-mode on that one, whatever else is here, and it is too
	// old (Pi)
	OldNode string `json:"oldNode,omitempty"`
	// Version is the agent's context-mode's, "" when it is off or its
	// version can't be read (ZCode's and OpenCode's are their command's)
	Version string `json:"version,omitempty"`
}

// ctxLane is how one kind of agent has context-mode: whether a has it
// on, switching it, and updating it (ctxmode_update.go).
type ctxLane struct {
	on  func(a *agent.Agent) (bool, error)
	set func(a *agent.Agent, on bool) error
	// files are those of a's that set or update may change, kept before
	// it runs
	files func(a *agent.Agent) []string
	// update updates a's context-mode with a's own command
	update func(a *agent.Agent) error
	// version is a's context-mode's version, "" when it can't be read
	version func(a *agent.Agent) string
}

var ctxLanes = map[string]ctxLane{
	"claude":   {on: ctxClaudeOn, set: ctxClaudeSet, files: ctxClaudeFiles, update: ctxClaudeUpdate, version: ctxClaudeVersion},
	"codex":    {on: ctxCodexOn, set: ctxCodexSet, files: func(a *agent.Agent) []string { return []string{ctxCodexConfig(a)} }, update: ctxCodexUpdate, version: ctxCodexVersion},
	"gemini":   {on: ctxExtensionOn, set: ctxExtensionSet, update: ctxExtensionUpdate, version: ctxExtensionVersion},
	"qwen":     {on: ctxExtensionOn, set: ctxExtensionSet, update: ctxExtensionUpdate, version: ctxExtensionVersion},
	"zcode":    {on: ctxZCodeOn, set: ctxZCodeSet, update: ctxZCodeUpdate},
	"opencode": {on: ctxOpenCodeOn, set: ctxOpenCodeSet, files: func(a *agent.Agent) []string { return ctxOpenCodeFiles(a) }, update: ctxOpenCodeUpdate, version: ctxOpenCodePkgVersion},
	"pi":       {on: ctxPiOn, set: ctxPiSet, update: ctxPiUpdate, version: ctxPiVersion},
	"omp":      {on: ctxOmpOn, set: ctxOmpSet, update: ctxOmpUpdate, version: ctxOmpVersion},
}

// ctxKind is the lane of an agent id: a Claude Code folder's (claude#x)
// is Claude Code's, an omp profile's omp's, a Pi's pi.
func ctxKind(id string) string {
	k, _, _ := strings.Cut(id, "#")
	k, _, _ = strings.Cut(k, "@")
	return k
}

var ctxMu sync.Mutex

// ctxRun runs bin with args from home, with env over magpie's own and
// node's folder on PATH (an agent's plugin install may run node), and
// nothing to answer it. A var for tests.
var ctxRun = func(bin string, env []string, args ...string) (string, error) {
	return ctxExec(bin, env, "", args...)
}

// ctxRunYes is ctxRun answering yes to the one question the command
// asks: Gemini's and Qwen's `extensions update` ask whether to go on, and
// the user's click on Update is that yes. A var for tests.
var ctxRunYes = func(bin string, env []string, args ...string) (string, error) {
	return ctxExec(bin, env, "y\n", args...)
}

func ctxExec(bin string, env []string, stdin string, args ...string) (string, error) {
	const timeout = 5 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := proc.CommandContext(ctx, bin, args...)
	cmd.Stdin = nil
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Dir = home()
	node, _ := ctxNode()
	cmd.Env = append(os.Environ(), "PATH="+ctxNodePath(biliPATH(bin, []string{node}, os.Getenv("PATH")), CtxModeNode))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	name := strings.TrimSuffix(filepath.Base(bin), ".exe")
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return text, fmt.Errorf("%s %s didn't finish in %s", name, strings.Join(args, " "), timeout)
		}
		if text == "" {
			text = err.Error()
		}
		return text, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), lastLines(text, 4))
	}
	return text, nil
}

// ctxNode is the node context-mode runs on and its version ("24.15.0"):
// the one a terminal runs when it is new enough, else the newest here that
// is, else the terminal's (proc.NodeFor). "" for either when there is none
// or it doesn't answer. A var for tests.
var ctxNode = func() (path, version string) {
	n, _ := proc.NodeFor(CtxModeNode)
	return n.Path, n.Version
}

// ctxAgents are the agents here with a lane: those that can't take
// context-mode from here (ctxCant) included, so the page says why. An
// agent whose folder an uninstall left (CLIMissing) is none.
func ctxAgents() []*agent.Agent {
	var out []*agent.Agent
	for _, a := range detected() {
		if _, ok := ctxLanes[ctxKind(a.ID)]; ok && !a.CLIMissing() {
			out = append(out, a)
		}
	}
	return out
}

// ctxCant is why a can't be switched from here: in WSL (it runs the
// distro's node and CLIs, which magpie doesn't run here), or with no
// command to install it with. Claude Code with none has one: the one
// magpie downloads (ctxGetClaude); a Pi's packages are its own files.
func ctxCant(a *agent.Agent) (wsl string, noCLI bool) {
	if a.WSL != "" {
		return a.WSL, false
	}
	switch ctxKind(a.ID) {
	case "claude", "pi":
		return "", false
	}
	return "", ctxBin(a) == ""
}

// ctxGetClaude downloads Anthropic's own build of Claude Code into
// magpie's cache, as the Claude sign-in does for a machine with none, and
// is its path. A var so tests never reach the network.
var ctxGetClaude = func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	r, err := claudecode.Latest(ctx)
	if err == nil {
		var p string
		if p, err = claudecode.Install(ctx, r, nil); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("context-mode is installed with Claude Code's own plugin command, and this computer has no claude command; downloading Claude Code for magpie failed: %w", err)
}

// ctxBin is the command of a's magpie runs to switch it: a Claude Code
// folder's is Claude Code's own (the one magpie downloaded when the user
// has none), an omp profile's omp.
func ctxBin(a *agent.Agent) string {
	switch ctxKind(a.ID) {
	case "claude":
		if a.ID == "claude" {
			return biliTool(a)
		}
		if p := proc.FindTool("claude"); p != "" {
			return p
		}
		return claudecode.Find()
	case "omp":
		return ompBin(ompPlace{a: a})
	case "zcode":
		// magpie's ZCode row is the app's; its zcode command is the CLI
		// that installs plugins for it
		if p := a.BinPath(); p != "" {
			return p
		}
		return proc.FindTool("zcode")
	}
	return a.BinPath()
}

// ReadCtxMode is context-mode for each agent here.
func ReadCtxMode() *CtxModeView {
	_, v := ctxNode()
	view := &CtxModeView{Node: v, NodeMin: CtxModeNode, NodeOK: v != "" && !agent.Newer(CtxModeNode, v), URL: CtxModeURL, Agents: []CtxModeAgent{}}
	if !view.NodeOK {
		view.Nodes = ctxNodesFound()
	}
	for _, a := range ctxAgents() {
		x := CtxModeAgent{ID: a.ID, Name: a.Name, Icon: a.Icon}
		if x.WSL, x.NoCLI = ctxCant(a); x.WSL != "" || x.NoCLI {
			// not read: ZCode's and omp's state is asked of their command,
			// and an agent in WSL's is the distro's
			view.Agents = append(view.Agents, x)
			continue
		}
		x.Get = ctxKind(a.ID) == "claude" && ctxBin(a) == ""
		on, err := ctxLanes[ctxKind(a.ID)].on(a)
		if err != nil {
			x.Err = err.Error()
		}
		x.On = on
		if view.NodeOK {
			x.OldNode = ctxOldNode(a)
		}
		if on {
			x.Version = ctxVersionOf(a)
		}
		view.Agents = append(view.Agents, x)
	}
	if st, err := ReadCtxModeStats(); err != nil {
		view.StatsErr = err.Error()
	} else {
		view.Stats = st
	}
	return view
}

// SetCtxMode gives context-mode to an agent, or takes it away, with that
// agent's own command.
func SetCtxMode(id string, on bool) (*CtxModeView, error) {
	ctxMu.Lock()
	defer ctxMu.Unlock()
	var a *agent.Agent
	for _, x := range ctxAgents() {
		if x.ID == id {
			a = x
		}
	}
	lane, ok := ctxLanes[ctxKind(id)]
	switch {
	case !ok:
		return nil, fmt.Errorf("context-mode isn't offered for %s", id)
	case a == nil:
		return nil, fmt.Errorf("%s isn't installed", id)
	}
	if wsl, noCLI := ctxCant(a); wsl != "" {
		return nil, fmt.Errorf("%s is in WSL %s, where it runs the distro's own Node.js and commands: magpie gives context-mode only to agents on this computer", a.Name, wsl)
	} else if noCLI {
		return nil, fmt.Errorf("context-mode is installed with %s's own command, which isn't on this computer: install %s's command line first", a.Name, a.Name)
	}
	if on {
		if err := ctxNodeErr(); err != nil {
			return nil, err
		}
		if v := ctxOldNode(a); v != "" {
			return nil, fmt.Errorf("%s runs context-mode itself, on the Node.js your terminal runs, v%s: context-mode needs %s or newer there", a.Name, v, CtxModeNode)
		}
	}
	now, err := lane.on(a)
	if err != nil {
		return nil, err
	}
	b := newBackups()
	if now != on {
		if lane.files != nil {
			for _, p := range lane.files(a) {
				if err := b.keep(a.ID, p); err != nil {
					return nil, err
				}
			}
		}
		if err := lane.set(a, on); err != nil {
			return nil, err
		}
		if now, err = lane.on(a); err != nil {
			return nil, err
		}
		if now != on {
			did := "installed"
			if !on {
				did = "removed"
			}
			return nil, fmt.Errorf("%s's command ran, but context-mode isn't %s there", a.Name, did)
		}
	}
	if on {
		if _, err := ctxRunsOn(a); err != nil {
			return nil, err
		}
	}
	v := ReadCtxMode()
	v.Restart, v.Backup = []string{id}, b.dir
	if b.dir != "" {
		pruneBackups()
	}
	return v, nil
}

// ctxNodeErr says why no node here can run context-mode, naming those
// that were found; nil when one can.
func ctxNodeErr() error {
	if _, v := ctxNode(); v == "" || agent.Newer(CtxModeNode, v) {
		had := "no Node.js was found"
		if v != "" {
			had = "Node.js is v" + v
		}
		if ns := ctxNodesFound(); len(ns) > 0 {
			var at []string
			for _, n := range ns {
				at = append(at, fmt.Sprintf("v%s (%s)", n.Version, n.Path))
			}
			had = "this computer has " + strings.Join(at, ", ")
		}
		return fmt.Errorf("context-mode needs Node.js %s or newer, and %s: install a newer Node.js first", CtxModeNode, had)
	}
	return nil
}

// ---- Claude Code ----

func ctxClaudeDir(a *agent.Agent) string {
	if a.ID == "claude" || a.Dir == "" {
		return claudeDir()
	}
	return a.Dir
}

// ctxClaudeEnv points a Claude Code folder's (claude#x) claude at its folder.
func ctxClaudeEnv(a *agent.Agent) []string {
	if a.ID == "claude" {
		return nil
	}
	return []string{"CLAUDE_CONFIG_DIR=" + ctxClaudeDir(a)}
}

func ctxClaudeFiles(a *agent.Agent) []string {
	d := ctxClaudeDir(a)
	return []string{filepath.Join(d, "settings.json"), filepath.Join(d, "plugins", "installed_plugins.json"), filepath.Join(d, "plugins", "known_marketplaces.json")}
}

// ctxClaudeState: Claude Code lists the plugin in installed_plugins.json,
// and its settings.json doesn't turn it off (enabledPlugins).
func ctxClaudeState(a *agent.Agent) (installed, enabled bool, err error) {
	d := ctxClaudeDir(a)
	var inst struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if raw, err := readClaudeJSON(filepath.Join(d, "plugins", "installed_plugins.json")); err != nil {
		return false, false, err
	} else if raw != nil {
		if err := json.Unmarshal(raw, &inst); err != nil {
			return false, false, fmt.Errorf("installed_plugins.json: %w", err)
		}
	}
	if r, ok := inst.Plugins[ctxPlugin]; !ok || len(r) == 0 || string(r) == "[]" || string(r) == "null" {
		return false, false, nil
	}
	var set struct {
		Enabled map[string]any `json:"enabledPlugins"`
	}
	if raw, err := readClaudeJSON(filepath.Join(d, "settings.json")); err != nil {
		return true, false, err
	} else if raw != nil {
		if err := json.Unmarshal(raw, &set); err != nil {
			return true, false, fmt.Errorf("settings.json: %w", err)
		}
	}
	return true, set.Enabled[ctxPlugin] != false, nil
}

func ctxClaudeOn(a *agent.Agent) (bool, error) {
	_, on, err := ctxClaudeState(a)
	return on, err
}

// ctxClaudeMarket: Claude Code has the context-mode marketplace already.
func ctxClaudeMarket(a *agent.Agent) bool {
	raw, err := readClaudeJSON(filepath.Join(ctxClaudeDir(a), "plugins", "known_marketplaces.json"))
	if err != nil || raw == nil {
		return false
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	_, ok := m[ctxName]
	return ok
}

func ctxClaudeSet(a *agent.Agent, on bool) error {
	bin, env := ctxBin(a), ctxClaudeEnv(a)
	installed, _, err := ctxClaudeState(a)
	if err != nil {
		return err
	}
	if bin == "" {
		// Claude Code here by its folder alone (Claude Desktop's Code tab,
		// an editor's extension): its plugins are that folder's, so the
		// Claude Code magpie downloads installs them there for every one
		if bin, err = ctxGetClaude(); err != nil {
			return err
		}
	}
	switch {
	case !on:
		_, err := ctxRun(bin, env, "plugin", "uninstall", ctxPlugin)
		return err
	case installed:
		// there, turned off in Claude Code: on again, as /plugin does
		_, err := ctxRun(bin, env, "plugin", "enable", ctxPlugin)
		return err
	}
	if !ctxClaudeMarket(a) {
		if _, err := ctxRun(bin, env, "plugin", "marketplace", "add", ctxMarket); err != nil {
			return err
		}
	}
	_, err = ctxRun(bin, env, "plugin", "install", ctxPlugin)
	return err
}

// ---- Codex ----

func ctxCodexConfig(a *agent.Agent) string { return filepath.Join(a.Dir, "config.toml") }

// ctxCodexRead is Codex's config.toml's marketplaces and plugins tables.
//
// The maps are kept for the file as it is, and given again until it
// changes (ctxCodexRead's callers only read them): the MCP hub asks on
// every call, and a config.toml Codex has added each trusted project to
// is large (one of 1.5 MB, 11k tables, took most of magpie's CPU parsing
// it again and again).
func ctxCodexRead(a *agent.Agent) (markets, plugins map[string]any, err error) {
	path := ctxCodexConfig(a)
	// looked at before it is read: a change after this is read with the
	// old look, which the next call doesn't match
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	codexRead.mu.Lock()
	r, ok := codexRead.of[path]
	codexRead.mu.Unlock()
	if ok && os.SameFile(r.fi, fi) && r.fi.Size() == fi.Size() && r.fi.ModTime().Equal(fi.ModTime()) {
		return r.markets, r.plugins, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var doc struct {
		Marketplaces map[string]any `toml:"marketplaces"`
		Plugins      map[string]any `toml:"plugins"`
	}
	// a failed parse (a file half written) is not kept: read again next
	// time. The projects are cut first: thousands of tables, a sixth of a
	// second to check against one another, none of them read here.
	if err := edit.UnmarshalTOML(edit.TOMLWithout(raw, "projects"), &doc); err != nil {
		return nil, nil, fmt.Errorf("config.toml: %w", err)
	}
	// kept only when changed a while ago: a file written again within its
	// clock's tick, as long as before, would look the same
	if time.Since(fi.ModTime()) > codexReadSettled {
		codexRead.mu.Lock()
		if codexRead.of == nil {
			codexRead.of = map[string]codexReadOf{}
		}
		codexRead.of[path] = codexReadOf{fi, doc.Marketplaces, doc.Plugins}
		codexRead.mu.Unlock()
	}
	return doc.Marketplaces, doc.Plugins, nil
}

const codexReadSettled = 2 * time.Second

// codexRead is ctxCodexRead's last read of each config.toml.
var codexRead struct {
	mu sync.Mutex
	of map[string]codexReadOf
}

type codexReadOf struct {
	fi               os.FileInfo
	markets, plugins map[string]any
}

// ctxCodexOn: config.toml has [plugins."context-mode@context-mode"], not
// enabled = false (codex-rs plugin config).
func ctxCodexOn(a *agent.Agent) (bool, error) {
	_, plugins, err := ctxCodexRead(a)
	if err != nil {
		return false, err
	}
	p, ok := plugins[ctxPlugin].(map[string]any)
	return ok && p["enabled"] != false, nil
}

func ctxCodexSet(a *agent.Agent, on bool) error {
	bin := ctxBin(a)
	if !on {
		_, err := ctxRun(bin, nil, "plugin", "remove", ctxPlugin)
		return err
	}
	markets, _, err := ctxCodexRead(a)
	if err != nil {
		return err
	}
	if _, ok := markets[ctxName]; !ok {
		if _, err := ctxRun(bin, nil, "plugin", "marketplace", "add", ctxMarket); err != nil {
			return err
		}
	}
	_, err = ctxRun(bin, nil, "plugin", "add", ctxPlugin)
	return err
}

// ---- Gemini CLI, Qwen Code ----

// ctxExtensionOn: the extension's folder is in the agent's extensions.
func ctxExtensionOn(a *agent.Agent) (bool, error) {
	fi, err := os.Stat(filepath.Join(a.Dir, "extensions", ctxName))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}

func ctxExtensionSet(a *agent.Agent, on bool) error {
	bin := ctxBin(a)
	if !on {
		_, err := ctxRun(bin, nil, "extensions", "uninstall", ctxName)
		return err
	}
	src := CtxModeURL
	if ctxKind(a.ID) == "qwen" {
		// Qwen installs it from the repository as a Claude marketplace's
		// plugin (docs/install/qwen.md)
		src += ":" + ctxName
	}
	// --consent answers the agent's own trust question, which magpie has
	// nobody to ask: the user's switch is the yes
	_, err := ctxRun(bin, nil, "extensions", "install", src, "--consent")
	return err
}

// ---- ZCode ----

// ctxZCodeOn asks `zcode plugins list --json`: ZCode keeps its plugins
// where only it reads them.
func ctxZCodeOn(a *agent.Agent) (bool, error) {
	out, err := ctxRun(ctxBin(a), nil, "plugins", "list", "--json")
	if err != nil {
		return false, err
	}
	var list []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return false, fmt.Errorf("zcode plugins list --json: %w", err)
	}
	return slices.ContainsFunc(list, func(p struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}) bool {
		return p.ID == ctxPlugin && p.Enabled
	}), nil
}

func ctxZCodeSet(a *agent.Agent, on bool) error {
	bin := ctxBin(a)
	if !on {
		_, err := ctxRun(bin, nil, "plugins", "uninstall", ctxPlugin)
		return err
	}
	// a marketplace added before answers that it is there: the install
	// after says whether that matters
	if out, err := ctxRun(bin, nil, "plugins", "marketplace", "add", ctxMarket); err != nil && !strings.Contains(strings.ToLower(out), "already") {
		return err
	}
	_, err := ctxRun(bin, nil, "plugins", "install", ctxPlugin)
	return err
}

// ---- OpenCode ----

// ctxOpenCodeFiles are OpenCode's global configs: opencode.json and
// opencode.jsonc in its folder.
func ctxOpenCodeFiles(a *agent.Agent) []string {
	return []string{filepath.Join(a.Dir, "opencode.json"), filepath.Join(a.Dir, "opencode.jsonc")}
}

// ctxOpenCodeEntry: s names the context-mode package, as `opencode plugin
// add` writes it (bare, or with a version).
func ctxOpenCodeEntry(s string) bool {
	return s == ctxName || strings.HasPrefix(s, ctxName+"@")
}

// ctxOpenCodeEntryOf returns the configured context-mode plugin spec from
// OpenCode's global config (OpenCode 2's plugins or OpenCode 1's plugin),
// or "" when absent.
func ctxOpenCodeEntryOf(a *agent.Agent) (string, error) {
	for _, p := range ctxOpenCodeFiles(a) {
		s := biliRead(p)
		if s == nil {
			continue
		}
		doc, ok := parseJSONC(s)
		if !ok {
			return "", fmt.Errorf("%s can't be read as JSON", filepath.Base(p))
		}
		for _, k := range []string{"plugins", "plugin"} {
			list, _ := doc[k].([]any)
			for _, x := range list {
				if s, _ := x.(string); ctxOpenCodeEntry(s) {
					return s, nil
				}
			}
		}
	}
	return "", nil
}

// ctxOpenCodeOn: a global config lists the package as a plugin, in
// OpenCode 2's plugins or OpenCode 1's plugin.
func ctxOpenCodeOn(a *agent.Agent) (bool, error) {
	spec, err := ctxOpenCodeEntryOf(a)
	return spec != "", err
}

// ctxOpenCodeOld: the opencode that answered out is 1.19, which has no
// `plugin add` or `plugin remove`.
func ctxOpenCodeOld(out string) bool {
	return strings.Contains(strings.ToLower(out), "unknown subcommand")
}

func ctxOpenCodeSet(a *agent.Agent, on bool) error {
	bin := ctxBin(a)
	if on {
		out, err := ctxRun(bin, nil, "plugin", "add", ctxName)
		if err != nil && ctxOpenCodeOld(out) {
			_, err = ctxRun(bin, nil, "plugin", ctxName, "--global")
		}
		return err
	}
	out, err := ctxRun(bin, nil, "plugin", "remove", ctxName)
	if err == nil || !ctxOpenCodeOld(out) {
		return err
	}
	// OpenCode 1.19: the entry `plugin context-mode --global` added is
	// taken out of each global config's plugin list, and nothing else
	for _, p := range ctxOpenCodeFiles(a) {
		s := biliRead(p)
		if s == nil {
			continue
		}
		doc, ok := parseJSONC(s)
		if !ok {
			return fmt.Errorf("%s can't be read as JSON", filepath.Base(p))
		}
		list, _ := doc["plugin"].([]any)
		keep := slices.DeleteFunc(slices.Clone(list), func(x any) bool { s, _ := x.(string); return ctxOpenCodeEntry(s) })
		if len(keep) == len(list) {
			continue
		}
		if err := edit.SetJSON(p, edit.KV{Path: "plugin", Value: keep}); err != nil {
			return err
		}
	}
	return nil
}

// ---- Pi, omp ----

func ctxPiOn(a *agent.Agent) (bool, error) {
	p, err := piPlaceOf(a.ID)
	if err != nil {
		return false, err
	}
	return p.has(p.piIdentity(ctxPiPkg))
}

func ctxPiSet(a *agent.Agent, on bool) error {
	var err error
	if on {
		_, err = InstallPiPackage(a.ID, ctxPiPkg)
	} else {
		_, err = RemovePiPackage(a.ID, ctxPiPkg)
	}
	return err
}

func ctxOmpOn(a *agent.Agent) (bool, error) {
	p, err := ompPlaceOf(a.ID)
	if err != nil {
		return false, err
	}
	xs, err := p.plugins()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(xs, func(x OmpPlugin) bool { return x.ID == ctxName && x.On }), nil
}

func ctxOmpSet(a *agent.Agent, on bool) error {
	if !on {
		_, err := RemoveOmpPlugin(a.ID, ctxName)
		return err
	}
	p, err := ompPlaceOf(a.ID)
	if err != nil {
		return err
	}
	if x, err := p.plugin(ctxName); err == nil && !x.On {
		// installed, switched off in omp: on again
		_, err := SetOmpPlugin(a.ID, ctxName, true)
		return err
	}
	_, err = InstallOmpPlugin(a.ID, ctxName)
	return err
}
