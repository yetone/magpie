package library

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/steady"
)

// Which Node context-mode runs on. An agent starts its server and hooks as
// `node`, so on the Node the agent's own PATH gives: a terminal's, the
// default of nvm, fnm, mise, volta or whatever set it up. Where that one is
// older than CtxModeNode and a new enough one is installed beside it
// (999gml269557 on X), context-mode's own files in the agent's folder are
// made to name that one by its path, as soon as the agent's command has
// written them: the agent then starts it whatever its PATH says. Nothing
// is written where the terminal's Node is new enough.
//
// What it was read to run (context-mode 2.2.24): Claude Code, Codex, ZCode,
// Gemini CLI and Qwen Code start `node …/server.mjs` and `node
// …/hook.mjs` as their plugin's files say. OpenCode and omp load it into
// their own process, on the Bun they are built with. Pi loads it into its
// own too, on the Node the terminal runs `pi` with, which can't be named
// from here: with an old one it isn't switched on (CtxModeAgent.OldNode).
//
// Nothing is remembered: the files say what they run. A path in them that
// still runs a new enough Node is left alone, magpie's or the user's own.
// One whose Node was removed, or put back to an old version, is picked
// again, or is `node` again once the terminal's will do. An update by the
// agent writes the files anew with `node`; KeepLinked's loop sees that
// (keepCtxNode). Codex asks once more to approve a plugin's hooks when
// their file changes, so it isn't changed again while the Node it names
// works.

// ctxNodeFiles are, for each kind of agent that starts context-mode with
// `node`, the files of the plugin that say so.
var ctxNodeFiles = map[string][]string{
	"claude": {".claude-plugin/plugin.json", "hooks/claude-code.json"},
	"codex":  {".codex-plugin/mcp.json", ".codex-plugin/hooks.json"},
	"zcode":  {".zcode-plugin/plugin.json", ".zcode-plugin/hooks.json"},
	"gemini": {"gemini-extension.json", "hooks/hooks.json"},
	"qwen":   {"qwen-extension.json", "hooks/qwen.json"},
}

// ctxPluginDirs are the folders a runs context-mode from, each inside a's
// own folder: none when it has none, or has a link to a copy of the
// user's elsewhere (`gemini extensions link`), which isn't written in.
func ctxPluginDirs(a *agent.Agent) []string {
	root, dirs := a.Dir, []string(nil)
	switch kind := ctxKind(a.ID); kind {
	case "claude":
		root = ctxClaudeDir(a)
		for _, r := range ctxClaudeInstalls(a) {
			d := r.InstallPath
			if d == "" && r.Version != "" {
				d = filepath.Join(root, "plugins", "cache", ctxName, ctxName, r.Version)
			}
			dirs = append(dirs, d)
		}
	case "codex":
		if v := ctxCodexVersion(a); v != "" {
			c := filepath.Join(root, "plugins", "cache", ctxName)
			dirs = append(dirs, filepath.Join(c, ctxName, v), filepath.Join(c, v))
		}
	case "zcode":
		raw, err := os.ReadFile(filepath.Join(root, "cli", "plugins", "installed_plugins.json"))
		if err != nil {
			return nil
		}
		var inst struct {
			Plugins []struct {
				ID          string `json:"id"`
				InstallPath string `json:"installPath"`
			} `json:"plugins"`
		}
		if json.Unmarshal(raw, &inst) != nil {
			return nil
		}
		for _, p := range inst.Plugins {
			if p.ID == ctxPlugin {
				dirs = append(dirs, p.InstallPath)
			}
		}
	default:
		dirs = append(dirs, filepath.Join(root, "extensions", ctxName))
	}
	var own []string
	for _, d := range dirs {
		st, err := os.Lstat(d)
		if err != nil || !st.IsDir() {
			continue
		}
		in, err1 := proc.RealPath(root)
		at, err2 := proc.RealPath(d)
		if err1 != nil || err2 != nil {
			continue
		}
		if rel, err := filepath.Rel(in, at); err == nil && rel != "." && filepath.IsLocal(rel) {
			own = append(own, d)
		}
	}
	return own
}

// ctxNodePaths are the files of a's context-mode that name its Node, those
// that are there.
func ctxNodePaths(a *agent.Agent) []string {
	files := ctxNodeFiles[ctxKind(a.ID)]
	if len(files) == 0 {
		return nil
	}
	var paths []string
	for _, d := range ctxPluginDirs(a) {
		for _, f := range files {
			p := filepath.Join(d, filepath.FromSlash(f))
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// ctxCommand is a command in one of those files.
var ctxCommand = lazyre.New(`("command"\s*:\s*)("(?:[^"\\]|\\.)*")`)

// ctxSplitNode is the Node a command runs, and for a hook's, a command
// line, what follows it; a server's command is the Node alone. ok is false
// for a command that runs no Node, or one by a path that isn't whole.
func ctxSplitNode(cmd string) (node, rest string, ok bool) {
	node = cmd
	if strings.Contains(cmd, "hook.mjs") {
		if q, after, found := strings.Cut(strings.TrimPrefix(cmd, `"`), `"`); cmd[0] == '"' {
			if !found {
				return "", "", false
			}
			node, rest = q, after
		} else {
			i := strings.IndexByte(cmd, ' ')
			if i < 0 {
				return "", "", false
			}
			node, rest = cmd[:i], cmd[i:]
		}
	}
	return node, rest, node == "node" || proc.IsNode(node) && filepath.IsAbs(filepath.FromSlash(node))
}

// ctxNodesIn are the Nodes raw, one of those files, runs.
func ctxNodesIn(raw []byte) []string {
	var nodes []string
	for _, m := range ctxCommand.FindAllSubmatch(raw, -1) {
		var cmd string
		if json.Unmarshal(m[2], &cmd) != nil {
			continue
		}
		if n, _, ok := ctxSplitNode(cmd); ok {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// ctxWithNode is raw with each command that runs a Node swap says to
// change running the one it gives instead, the rest of the file as it was.
func ctxWithNode(raw []byte, kind string, swap func(node string) (to string, ok bool)) []byte {
	return ctxCommand.ReplaceAllFunc(raw, func(b []byte) []byte {
		m := ctxCommand.FindSubmatch(b)
		var cmd string
		if m == nil || json.Unmarshal(m[2], &cmd) != nil {
			return b
		}
		node, rest, ok := ctxSplitNode(cmd)
		if !ok {
			return b
		}
		to, ok := swap(node)
		if !ok {
			return b
		}
		if rest != "" {
			if to = ctxHookNode(kind, runtime.GOOS, to); to == "" {
				return b
			}
		}
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		if enc.Encode(to+rest) != nil {
			return b
		}
		return append(append([]byte{}, m[1]...), bytes.TrimSpace(out.Bytes())...)
	})
}

// ctxHookNode is node as a hook's command line has it, for the shell kind's
// agent runs hooks with on goos; "" when that line can't hold it.
//
// On Windows Claude Code, Gemini CLI and Qwen Code run hooks with Git's
// bash or PowerShell, Codex and ZCode with cmd: a path in quotes is run by
// bash, printed by PowerShell, and has its quotes taken off by cmd /C. So
// it goes in without any, by its short name (PROGRA~1) when it has a space,
// with / for the first three and \ for cmd, which reads / as an option.
func ctxHookNode(kind, goos, node string) string {
	if node == "node" {
		return node
	}
	if goos == "windows" {
		if node = proc.ShortPath(node); ctxShellMeta.MatchString(node) || strings.Contains(node, " ") {
			return ""
		}
		if kind == "codex" || kind == "zcode" {
			return strings.ReplaceAll(node, "/", `\`)
		}
		return strings.ReplaceAll(node, `\`, "/")
	}
	if !ctxShellWord.MatchString(node) {
		if strings.ContainsAny(node, "\"$`\\\n") {
			return ""
		}
		return `"` + node + `"`
	}
	return node
}

var (
	ctxShellWord = lazyre.New(`^[A-Za-z0-9_@%+=:,./-]+$`)
	// what cmd, PowerShell or bash reads as its own in a bare word
	ctxShellMeta = lazyre.New("[\"'$`&|<>^%;(){}*?#!]")
)

// ctxRunsOn makes a's context-mode run on a Node that is new enough, and
// says whether a file of it was changed. Nothing is when a has no
// context-mode, or no Node here is new enough. ctxMu is held.
func ctxRunsOn(a *agent.Agent) (changed bool, err error) {
	if a.WSL != "" {
		return false, nil // the distro's own
	}
	kind := ctxKind(a.ID)
	paths := ctxNodePaths(a)
	if len(paths) == 0 {
		return false, nil
	}
	// whether `node` will do for a, and whether the shell said so
	plain := sync.OnceValues(func() (ok, known bool) {
		n, known := proc.TerminalNode()
		ok = n.AtLeast(CtxModeNode)
		if ok && known && kind == "codex" {
			// Codex hands a hook to the login shell, which can put
			// another Node first
			h, said := proc.LoginShellNode()
			ok = !said || h.AtLeast(CtxModeNode)
		}
		return ok, known
	})
	swap := func(node string) (string, bool) {
		if node == "node" {
			if ok, _ := plain(); ok {
				return "", false
			}
		} else {
			p := filepath.FromSlash(node)
			if n := proc.NodeAt(p); n.AtLeast(CtxModeNode) {
				return "", false
			} else if _, err := os.Stat(p); n.Version == "" && !errors.Is(err, fs.ErrNotExist) {
				return "", false // it didn't answer: not known to be gone or old
			}
			if ok, known := plain(); ok && known {
				return "node", true
			}
		}
		if n, ok := proc.NodeFor(CtxModeNode); ok {
			return n.Path, true
		}
		return "", false
	}
	for _, p := range paths {
		st, err1 := os.Stat(p)
		raw, err2 := os.ReadFile(p)
		if err := errors.Join(err1, err2); err != nil {
			return changed, err
		}
		now := ctxWithNode(raw, kind, swap)
		if bytes.Equal(now, raw) {
			continue
		}
		if !json.Valid(now) {
			return changed, fmt.Errorf("%s isn't JSON magpie can edit", p)
		}
		if err := steady.WriteFile(p, now, st.Mode().Perm()); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

// ctxNodeLook is what keepCtxNode saw last: the agents that can have
// context-mode and when they were looked up, the files with the Nodes they
// name, and when it last asked which Node `node` is.
type ctxNodeLook struct {
	agents   []*agent.Agent
	looked   time.Time
	stamp    string
	answered time.Time
}

var ctxNodeSeen ctxNodeLook // under ctxMu

// ctxNodeEvery is how often a `node` in those files is held against the
// terminal's again: its default can be changed with no file changing here.
const ctxNodeEvery = 10 * time.Minute

// keepCtxNode is ctxRunsOn for every agent, from KeepLinked's loop: after
// an agent updated context-mode itself, after the user removed the Node it
// ran on, or made an old one the terminal's. A round where nothing changed
// reads those few files and nothing else; the agents and the login shell
// are asked every ctxNodeEvery at most.
func keepCtxNode() {
	if !ctxMu.TryLock() {
		return // a switch or an update is running, and does it itself
	}
	defer ctxMu.Unlock()
	seen := &ctxNodeSeen
	if seen.looked.IsZero() || time.Since(seen.looked) >= ctxNodeEvery {
		seen.looked, seen.agents = time.Now(), nil
		for _, a := range ctxAgents() {
			if ctxNodeFiles[ctxKind(a.ID)] != nil && a.WSL == "" {
				seen.agents = append(seen.agents, a)
			}
		}
	}
	var have []*agent.Agent
	var stamp strings.Builder
	plain := false
	for _, a := range seen.agents {
		paths := ctxNodePaths(a)
		if len(paths) > 0 {
			have = append(have, a)
		}
		for _, p := range paths {
			raw, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			for _, n := range slices.Compact(ctxNodesIn(raw)) {
				fmt.Fprintln(&stamp, p, n)
				if n == "node" {
					plain = true
				} else if st, err := os.Stat(filepath.FromSlash(n)); err == nil {
					fmt.Fprintln(&stamp, st.Size(), st.ModTime().UnixNano())
				}
			}
		}
	}
	if now := stamp.String(); now == seen.stamp && (!plain || time.Since(seen.answered) < ctxNodeEvery) {
		return
	} else {
		seen.stamp, seen.answered = now, time.Now()
	}
	for _, a := range have {
		if _, err := ctxRunsOn(a); err != nil {
			log.Println("library: context-mode's Node.js:", a.ID, err)
		}
	}
}

// ctxNodePath is path, a PATH, for running what needs a Node min or newer:
// as it is when the node it gives is, or when no Node here is; else with
// the folder of one that is before the rest.
func ctxNodePath(path, min string) string {
	if proc.NodeOn(filepath.SplitList(path)).AtLeast(min) {
		return path
	}
	n, ok := proc.NodeFor(min)
	if !ok {
		return path
	}
	return filepath.Dir(n.Path) + string(os.PathListSeparator) + path
}

// CtxModeNodeAt is a Node found here, for the page to say which.
type CtxModeNodeAt struct {
	Version string `json:"version"`
	Path    string `json:"path"`
}

// ctxNodesFound are the Nodes here, the terminal's first.
func ctxNodesFound() []CtxModeNodeAt {
	var out []CtxModeNodeAt
	for _, n := range proc.NodesFound() {
		out = append(out, CtxModeNodeAt{n.Version, n.Path})
	}
	return out
}

// ctxOldNode is the version of the Node the terminal runs, when a runs
// context-mode in its own process on that one and it is too old: Pi's. ""
// when it will do, or isn't known.
func ctxOldNode(a *agent.Agent) string {
	if ctxKind(a.ID) != "pi" {
		return ""
	}
	if n, known := proc.TerminalNode(); known && !n.AtLeast(CtxModeNode) {
		return n.Version
	}
	return ""
}
