package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/agent"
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
		tmp, err := os.MkdirTemp("", "magpie-agy-")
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

// agyStage puts at dst the copy of plugin b's folder `agy plugin install`
// is given, with what agy 1.6.4 doesn't do of its own (each tried with it):
//   - its folder is named after the manifest's name, which is b's here;
//   - it takes a plugin with a plugin.json at its root as its own and
//     leaves the Claude hooks out without a word, so such a file goes unless
//     the plugin has Antigravity's hooks or servers beside it, or a
//     .antigravity-plugin manifest;
//   - a skill, command or subagent naming ${CLAUDE_PLUGIN_ROOT} is left as
//     it is, and nothing gives the text or a hook's command that folder:
//     both are the library's folder, as in the parts magpie gives an agent;
//   - the servers are magpie's to give (agyLane).
func agyStage(b *Plugin, dst string) error {
	from := pluginDir(b.Name)
	if err := coworkCopy(from, dst, nativeToken(b)); err != nil {
		return err
	}
	in := func(p string) string { return filepath.Join(dst, filepath.FromSlash(p)) }
	claude, root, agys := in(".claude-plugin/plugin.json"), in("plugin.json"), in(".antigravity-plugin/plugin.json")
	man, err := readJSONFile(claude)
	if err != nil {
		return fmt.Errorf("plugin.json: %w", err)
	}
	texts := []string{in("commands"), in("agents")}
	named := append(manifestList(man["commands"]), manifestList(man["agents"])...)
	if m, ok := man["commands"].(map[string]any); ok { // each under a name of its own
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
	own := isFile(agys) || isFile(root) && (isFile(in("hooks.json")) || isFile(in("mcp_config.json")))
	if !own {
		if err := agyHooks(b.Name, dst, man); err != nil {
			return err
		}
		if err := os.Remove(root); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, p := range []string{claude, agys, root} {
		if !isFile(p) {
			continue
		}
		if err := patchJSON(p, func(m map[string]any) {
			m["name"] = b.Name
			delete(m, "mcpServers")
			if !own {
				delete(m, "hooks") // all of them are in hooks/hooks.json now
			}
		}); err != nil {
			return err
		}
	}
	if err := os.Remove(in(".mcp.json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return agyServers(b, in("mcp_config.json"))
}

// agyServers takes out of the mcp_config.json a plugin brings for
// Antigravity the servers the library has of it, which magpie gives
// Antigravity itself: with both, their tools would be there twice.
func agyServers(b *Plugin, p string) error {
	if !isFile(p) {
		return nil
	}
	return patchJSON(p, func(m map[string]any) {
		servers, _ := m["mcpServers"].(map[string]any)
		for name, lib := range b.MCPNames {
			if len(lib) > 0 {
				delete(servers, name)
			}
		}
		for _, name := range b.MCP {
			delete(servers, name)
		}
	})
}

// agyTexts resolves the plugin's folders in the text the agent reads: every
// SKILL.md of the copy at dst, and the Markdown under texts.
func agyTexts(dst string, texts []string, sub func(string) string) error {
	return filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() != "SKILL.md" && (!strings.EqualFold(filepath.Ext(p), ".md") || !slices.ContainsFunc(texts, func(t string) bool {
			return p == t || strings.HasPrefix(p, t+string(filepath.Separator))
		})) {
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
// Codex does (codexPluginHookEnv).
func agyHooks(name, dst string, man map[string]any) error {
	std := filepath.Join(dst, "hooks", "hooks.json")
	var docs []map[string]any
	read := func(p string) error {
		m, err := readJSONFile(p)
		if errors.Is(err, fs.ErrNotExist) {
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
	for _, v := range manifestList(man["hooks"]) {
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
			if !ok {
				continue // a description beside the events
			}
			for _, g := range groups {
				g, _ := g.(map[string]any)
				hooks, _ := g["hooks"].([]any)
				for _, h := range hooks {
					if h, _ := h.(map[string]any); h != nil {
						if cmd := plStr(h["command"]); cmd != "" {
							h["command"] = codexPluginHookEnv(sub(quoteRoot(pluginEnvRefs(cmd, name), root)), name)
						}
					}
				}
			}
			was, _ := all[event].([]any)
			all[event] = append(was, groups...)
		}
	}
	if len(all) == 0 {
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
