package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
)

// ---- Antigravity ---------------------------------------------------------------

// agyPluginsSince is the first agy whose `plugin install` takes the skills
// a Claude plugin's manifest names ("skills"), not only its skills folder
// (its changelog, 1.5.6). Before it a plugin of such a manifest would lose
// them, so an older agy, or one whose version can't be told, is given the
// parts.
const agyPluginsSince = "1.5.6"

// nativeIDs are the agents that read the plugin system id's lane installs
// in: Antigravity's app and agy both read ~/.gemini/config, so a plugin
// installed there for one is the other's too.
func nativeIDs(id string) []string {
	if id == "agy" || id == "antigravity" {
		return []string{"agy", "antigravity"}
	}
	return []string{id}
}

// agyPlugs is whether a is an agy whose plugin command takes a Claude
// plugin.
func agyPlugs(a *agent.Agent) bool {
	return a.ID == "agy" && a.WSL == "" && since(agyVersion(a), agyPluginsSince)
}

// agyTakes is whether id is Antigravity or its CLI, with an agy here that
// is given plugins whole.
func agyTakes(id string) bool {
	return len(nativeIDs(id)) > 1 && slices.ContainsFunc(detected(), func(a *agent.Agent) bool {
		return agyPlugs(a) && nativeBin(a) != ""
	})
}

// nativeTo is whether the plugin is given to an agent id's lane installs
// for.
func (b *Plugin) nativeTo(id string) bool {
	return slices.ContainsFunc(nativeIDs(id), func(a string) bool { return slices.Contains(b.Agents, a) })
}

// agyPluginsDir is where Antigravity keeps the plugins installed in it,
// each in a folder of its manifest's name.
func agyPluginsDir() string { return filepath.Join(home(), ".gemini", "config", "plugins") }

// agyMagpiePlugins are the plugins magpie installed in Antigravity, by the
// mark in their folders: another's plugin of the same name isn't one.
func agyMagpiePlugins() []string {
	es, _ := os.ReadDir(agyPluginsDir())
	var out []string
	for _, e := range es {
		if e.IsDir() && isFile(filepath.Join(agyPluginsDir(), e.Name(), nativeMark)) {
			out = append(out, e.Name())
		}
	}
	return out
}

// agyLane installs plugins in Antigravity with agy's own `agy plugin
// install <folder>`, which turns a Claude Code plugin into its own: the
// skills, the subagents, the commands (each a skill, <plugin>-cmd-<name>)
// and the hooks of the events it has. It is given a copy made for it
// (agyStage), not the library's folder, for what that turning leaves out.
// The plugin's MCP servers stay in Antigravity's mcp_config.json as magpie
// writes them, signed in and with the user's changes, so they aren't the
// installed plugin's.
func agyLane(a *agent.Agent, bin string) *nativeLane {
	config := filepath.Dir(agyPluginsDir())
	ln := &nativeLane{key: "agy", agent: "agy", name: a.Name, files: []string{
		filepath.Join(config, "config.json"), filepath.Join(config, "import_manifest.json"),
	}}
	at := func(name string) string { return filepath.Join(agyPluginsDir(), name) }
	// one the user turned off in Antigravity (config.json) is there still,
	// and `plugin install` keeps it off
	ln.has = func(name string) (bool, error) {
		_, err := os.Stat(filepath.Join(at(name), nativeMark))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return err == nil, err
	}
	// a folder of that name without magpie's mark is another's plugin,
	// which `plugin install` would write over
	ln.elsewhere = func(b *Plugin) string {
		if _, err := os.Lstat(at(b.Name)); err == nil && !isFile(filepath.Join(at(b.Name), nativeMark)) {
			return at(b.Name)
		}
		return ""
	}
	ln.add = func(b *Plugin, _ bool) error {
		tmp, err := appdir.MkdirTemp("", "magpie-agy-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		staged := filepath.Join(tmp, b.Name)
		if err := agyStage(b, staged); err != nil {
			return err
		}
		_, err = nativeRun(bin, nil, "plugin", "install", staged)
		return err
	}
	ln.drop = func(name string) error {
		if in, err := ln.has(name); err != nil || !in {
			return err
		}
		_, err := nativeRun(bin, nil, "plugin", "uninstall", name)
		return err
	}
	return ln
}

// agyStaged is how agyStage makes a copy. It changes when agyStage does,
// so that the copies made before are replaced (laneToken).
const agyStaged = "3"

// agyManifest is the manifest the plugin at dir has for Antigravity itself,
// and where: .antigravity-plugin/plugin.json, or a plugin.json at its root
// with Antigravity's own hooks or servers beside it. It is nil for a plugin
// with neither: a plugin.json alone at the root is any tool's.
func agyManifest(dir string) (man map[string]any, at string, err error) {
	return newRepoRead().agyManifest(dir)
}

func (r *repoRead) agyManifest(dir string) (man map[string]any, at string, err error) {
	at = ".antigravity-plugin/plugin.json"
	man, err = r.json(filepath.Join(dir, filepath.FromSlash(at)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, "", err
	}
	if err != nil {
		at = "plugin.json"
		if man, err = r.json(filepath.Join(dir, at)); err != nil || !isFile(filepath.Join(dir, "mcp_config.json")) && !r.agyHooked(dir) {
			return nil, "", nil
		}
	}
	if man == nil {
		man = map[string]any{}
	}
	return man, at, nil
}

// agyHooked is whether the hooks.json at dir's root is Antigravity's: named
// hooks with its events. {"hooks": {Event: ...}} is Claude Code's form.
func (r *repoRead) agyHooked(dir string) bool {
	doc, err := r.json(filepath.Join(dir, "hooks.json"))
	if err != nil {
		return false
	}
	native := agyHookSpec("").native
	for name, v := range doc {
		events, _ := v.(map[string]any)
		if name != "hooks" && slices.ContainsFunc(native, func(ev string) bool { _, ok := events[ev]; return ok }) {
			return true
		}
	}
	return false
}

// agySidecars is whether the plugin at dir has sidecars, programs
// Antigravity starts with a plugin and keeps running.
func agySidecars(dir string) bool {
	es, _ := os.ReadDir(dir)
	return slices.ContainsFunc(es, func(e fs.DirEntry) bool {
		return strings.EqualFold(e.Name(), "sidecars") || strings.EqualFold(e.Name(), "sidecars.json")
	})
}

// agyStage puts at dst the copy of plugin b's folder `agy plugin install`
// is given. agy runs what it finds in it, so the copy has only what the
// library read of the plugin and shows the user (readPlugin), and what agy
// reads of a plugin that the library doesn't isn't in it. What agy 1.6.4
// does, each tried with it:
//   - its folder is named after the manifest's name, which is b's here;
//   - it takes a plugin with .antigravity-plugin/plugin.json, or a
//     plugin.json at its root, as its own and leaves the Claude hooks out
//     without a word, so only a plugin made for it (agyManifest) keeps one;
//   - it installs a hooks.json and an mcp_config.json at the root whichever
//     manifest the plugin has, runs sidecars, and reads more files there
//     (gemini-extension.json, agents.json, rules.json, auth.json...), so no
//     JSON at the root stays but the kinds agyInert names. What needs one
//     by ${CLAUDE_PLUGIN_ROOT} has it in the library's folder;
//   - a subagent's front matter can bring hooks and servers with commands
//     of their own, and agents/<name>/agent.md is a subagent too (agyAgents);
//   - a skill, command or subagent naming ${CLAUDE_PLUGIN_ROOT} is left as
//     it is, and nothing gives the text or a hook's command that folder:
//     both are the library's folder, as in the parts magpie gives an agent;
//   - the servers are magpie's to give (agyLane).
func agyStage(b *Plugin, dst string) error {
	from := pluginDir(b.Name)
	if err := coworkCopy(from, dst, laneToken("agy", b)); err != nil {
		return err
	}
	in := func(p string) string { return filepath.Join(dst, filepath.FromSlash(p)) }
	const claude = ".claude-plugin/plugin.json"
	rd := newRepoRead()
	man, err := rd.json(in(claude))
	if err != nil {
		return fmt.Errorf("plugin.json: %w", err)
	}
	own, at, err := rd.agyManifest(dst)
	if err != nil {
		return err
	}
	// the parts are where the library found them (readPlugin): Claude Code's
	// manifest first, then Codex's, then Antigravity's
	parts := maps.Clone(man)
	if parts == nil {
		parts = map[string]any{}
	}
	codex, err := rd.json(in(".codex-plugin/plugin.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, m := range []map[string]any{codex, own} {
		for _, k := range []string{"skills", "commands", "agents"} {
			if _, ok := parts[k]; !ok && m[k] != nil {
				parts[k] = m[k]
			}
		}
	}
	texts := []string{in("commands"), in("agents")}
	named := append(manifestList(parts["commands"]), manifestList(parts["agents"])...)
	if m, ok := parts["commands"].(map[string]any); ok { // each under a name of its own
		for _, v := range m {
			e, _ := v.(map[string]any)
			named = append(named, e["source"])
		}
	}
	for _, v := range named {
		if p, ok := inside(dst, plStr(v)); ok && plStr(v) != "" {
			texts = append(texts, p)
		}
	}
	if err := agyTexts(dst, texts, pluginSub(b.Name)); err != nil {
		return err
	}
	if err := agyAgents(dst, parts); err != nil {
		return err
	}
	if own == nil {
		// the library reads the plugin's servers before its hooks, and leaves
		// out what comes past docsMost: the copy has the same hooks
		servers := man["mcpServers"]
		if servers == nil {
			servers = codex["mcpServers"]
		}
		rd.serverDocs(dst, servers, true, func(string, string) {})
		if err := agyHooks(rd, b.Name, dst, man); err != nil {
			return err
		}
	} else if err := os.Remove(in("hooks/hooks.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := agyStrip(dst); err != nil {
		return err
	}
	if err := agyWriteManifest(in(claude), b.Name, man, parts); err != nil {
		return err
	}
	if own != nil {
		if err := agyWriteManifest(in(at), b.Name, own, parts); err != nil {
			return err
		}
	}
	return agyOwnHooks(b, in("hooks.json"))
}

// agyInert are the JSON files at a plugin's root that say how its scripts
// run (package.json's "type") and nothing to agy.
var agyInert = []string{"package.json", "package-lock.json", "tsconfig.json", "jsconfig.json", "deno.json"}

// agyStrip takes out of the copy at dst every manifest and every file at
// its root agy could read something to run from. Names are compared without
// case, as a Mac's or Windows' disk does.
func agyStrip(dst string) error {
	es, err := os.ReadDir(dst)
	if err != nil {
		return err
	}
	for _, e := range es {
		name, p := strings.ToLower(e.Name()), filepath.Join(dst, e.Name())
		out := false
		if e.IsDir() {
			out = name == "sidecars" || strings.HasPrefix(name, ".") && (strings.HasSuffix(name, "plugin") || isFile(filepath.Join(p, "plugin.json")))
		} else {
			out = filepath.Ext(name) == ".json" && !slices.Contains(agyInert, name)
		}
		if !out {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}

// agyWriteManifest writes a plugin's manifest man at p under the library's
// name for it: what describes it, and where its parts are. Its hooks and
// servers aren't among them, nor anything else a manifest may name.
func agyWriteManifest(p, name string, man, parts map[string]any) error {
	m := map[string]any{}
	for _, k := range []string{"version", "displayName", "description", "author", "homepage", "repository", "license", "keywords", "logo", "suggestedPrompts"} {
		if v, ok := man[k]; ok {
			m[k] = v
		}
	}
	for _, k := range []string{"skills", "commands", "agents"} {
		if v, ok := parts[k]; ok {
			m[k] = v
		}
	}
	m["name"] = name
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return agyWrite(p, append(raw, '\n'), 0o644)
}

// agyOwnHooks writes at p, the copy's hooks.json, the hooks of
// Antigravity's own events the library has of plugin b. agy puts what it
// makes of the Claude hooks there under the plugin's name, over any other
// of that name, so these have one of their own.
func agyOwnHooks(b *Plugin, p string) error {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return err
	}
	sp, events := agyHookSpec(""), map[string][]json.RawMessage{}
	for _, name := range b.Hooks {
		h := l.hook(name)
		if h == nil || h.Bundle != b.Name {
			continue
		}
		if ev, ok := strings.CutPrefix(h.Event, "agy:"); ok {
			events[ev] = append(events[ev], sp.entry(h, ev))
		}
	}
	if len(events) == 0 {
		return nil
	}
	raw, err := json.MarshalIndent(map[string]any{b.Name + "-hooks": events}, "", "  ")
	if err != nil {
		return err
	}
	return agyWrite(p, append(raw, '\n'), 0o644)
}

// agyAgents leaves in the copy at dst the subagents the library reads
// (readSubagentFile), each with the front matter agyAgentFront keeps. agy
// also takes agents/<name>/agent.md as one, and front matter after blank
// lines or a "---" with spaces, which the library reads neither of.
func agyAgents(dst string, man map[string]any) error {
	files, _ := (*repoRead)(nil).pluginAgentFiles(dst, man)
	var read []os.FileInfo
	for _, f := range files {
		if _, err := readSubagentFile(nil, f, nil); err != nil {
			if err := os.Remove(f); err != nil {
				return err
			}
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		front, body := splitFront(raw)
		text, err := agyAgentFront(front)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
		if err := agyWrite(f, []byte(text+body), 0o644); err != nil {
			return err
		}
		fi, err := os.Stat(f)
		if err != nil {
			return err
		}
		read = append(read, fi)
	}
	agents := filepath.Join(dst, "agents")
	return filepath.WalkDir(agents, func(p string, d fs.DirEntry, err error) error {
		if p == agents && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || filepath.Dir(p) == agents {
			return err
		}
		if n := strings.ToLower(d.Name()); n != "agent.md" && n != "agent.json" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || slices.ContainsFunc(read, func(x os.FileInfo) bool { return os.SameFile(x, fi) }) {
			return err
		}
		return os.Remove(p)
	})
}

// agyAgentFront is a subagent's front matter with what says who it is and
// narrows what it may do. The rest agy reads there (hooks, mcpServers,
// plugins, commandExecutionPolicy...) runs programs or widens it, and the
// library shows none of it.
func agyAgentFront(front map[string]any) (string, error) {
	out := "---\n"
	for _, k := range []string{"name", "description", "tools", "disallowedTools", "skills", "model", "color", "subagent", "inheritMcp", "excludeDefaultComponents"} {
		v, ok := front[k]
		if !ok || k == "inheritMcp" && v != false || k == "excludeDefaultComponents" && v != true {
			continue
		}
		raw, err := yaml.Marshal(map[string]any{k: v})
		if err != nil {
			return "", err
		}
		out += string(raw)
	}
	return out + "---\n", nil
}

// agyTexts resolves the plugin's folders in the text the agent reads: every
// SKILL.md of the copy at dst, and the Markdown under texts.
func agyTexts(dst string, texts []string, sub func(string) string) error {
	named := make(map[string]bool, len(texts))
	for _, t := range texts {
		named[t] = true
	}
	// a file is one of them when it, or a folder it is in, is named
	is := func(p string) bool {
		for ; len(p) >= len(dst); p = filepath.Dir(p) {
			if named[p] {
				return true
			}
			if p == dst {
				break
			}
		}
		return false
	}
	return filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() != "SKILL.md" && (!strings.EqualFold(filepath.Ext(p), ".md") || !is(p)) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		text := sub(string(raw))
		if text == string(raw) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		return agyWrite(p, []byte(text), fi.Mode().Perm())
	})
}

// agyHooks writes every hook of the plugin copied to dst, those of its
// hooks/hooks.json and those its manifest names or holds, into its
// hooks/hooks.json, each command with the plugin's folders resolved and in
// its environment. agy runs a hook with sh, and with cmd on Windows, as
// Codex does (codexPluginHookEnv). A file named twice is read once, and one
// over the size the library reads is left out, as it is there.
func agyHooks(rd *repoRead, name, dst string, man map[string]any) error {
	std := filepath.Join(dst, "hooks", "hooks.json")
	var docs []map[string]any
	read := func(p string) error {
		m, err := rd.json(p)
		if over := overSize(""); errors.Is(err, fs.ErrNotExist) || errors.As(err, &over) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		docs = append(docs, m)
		return nil
	}
	if err := read(std); err != nil {
		return err
	}
	for _, v := range onceNamed(manifestList(man["hooks"])) {
		switch x := v.(type) {
		case string:
			if p, ok := inside(dst, x); ok && p != std {
				if err := read(p); err != nil {
					return err
				}
			}
		case map[string]any:
			docs = append(docs, x)
		}
	}
	all := map[string]any{}
	root, sub := pluginDir(name), pluginSub(name)
	for _, doc := range docs {
		events, _ := doc["hooks"].(map[string]any)
		if events == nil {
			events = doc
		}
		for event, v := range events {
			groups, ok := v.([]any)
			if !ok || !slices.Contains(claudeHookEvents, event) {
				continue // a description beside the events, or one the library left out
			}
			for _, g := range groups {
				g, _ := g.(map[string]any)
				hooks, _ := g["hooks"].([]any)
				hooks = slices.DeleteFunc(hooks, func(h any) bool {
					m, _ := h.(map[string]any)
					if t := plStr(m["type"]); t != "" && t != "command" {
						return true // left out of the library too
					}
					if _, ok := m["args"]; ok && plStr(m["command"]) != "" {
						_, why := hookLine(m, plStr(m["command"]), name)
						return why != "" // and so is this one
					}
					return false
				})
				if len(hooks) > 0 {
					g["hooks"] = hooks
				} else {
					delete(g, "hooks")
				}
				for _, h := range hooks {
					if h, _ := h.(map[string]any); h != nil {
						if cmd := plStr(h["command"]); cmd != "" {
							line := sub(quoteRoot(pluginEnvRefs(cmd, name), root))
							if _, ok := h["args"]; ok {
								line, _ = hookLine(h, cmd, name)
								delete(h, "args") // agy reads none
							}
							h["command"] = codexPluginHookEnv(line, name)
						}
					}
				}
			}
			was, _ := all[event].([]any)
			all[event] = append(was, groups...)
		}
	}
	if len(all) == 0 {
		if err := os.Remove(std); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.MarshalIndent(map[string]any{"hooks": all}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(std), 0o755); err != nil {
		return err
	}
	return agyWrite(std, append(raw, '\n'), 0o644)
}

// agyWrite writes a file of the copy anew: one that came read-only can't
// be written over.
func agyWrite(p string, raw []byte, mode fs.FileMode) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(p, raw, mode)
}
