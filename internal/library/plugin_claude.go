package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// Claude Code is given a plugin as its folder, whole (plugin_native.go), and
// runs more of a folder than the four kinds of parts the Library has: mods
// (JavaScript in Claude Code's own process), monitors it keeps running, LSP
// servers, hooks that aren't commands, a command for a status line. No other
// agent is given any of them, so they are no items of the Library with a
// switch; but they run here, as the user, and magpie put them there. So each
// is named with what it runs, before the plugin is installed and after.
// (code.claude.com/docs/en/plugins-reference; claude 2.1.356)

// ClaudePart is a part of a plugin only Claude Code runs or reads, from the
// plugin it is given whole.
type ClaudePart struct {
	// Kind is "mod", "monitor", "LSP server", "MCP server", "hook",
	// "setting", "output style", "theme", "workflow" or "program"
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Runs is the command it runs, the address it sends to or the prompt it
	// gives, as the plugin wrote it; "" when Name is the file itself
	Runs string `json:"runs,omitempty"`
}

// ownHook is a hook that only Claude Code runs, and what is said of it in a
// plugin Claude Code isn't given whole, unless that is said already.
type ownHook struct {
	part ClaudePart
	left PluginLeft
}

// claudeHook is the hook hm of event ev as a part of Claude Code's own.
func claudeHook(ev, matcher string, hm map[string]any) ClaudePart {
	p := ClaudePart{Kind: "hook", Name: ev}
	if matcher != "" {
		p.Name += " (" + matcher + ")"
	}
	switch t := plStr(hm["type"]); t {
	case "", "command":
		p.Runs = claudeText(hm)
	case "http":
		p.Runs = plStr(hm["url"])
	case "mcp_tool":
		p.Runs = strings.TrimSpace(plStr(hm["server"]) + " " + plStr(hm["tool"]))
	default:
		p.Runs = plStr(hm["prompt"])
	}
	if t := plStr(hm["type"]); p.Runs == "" && t != "" {
		p.Runs = t
	}
	return p
}

// claudeText is the command line of a hook, a server or a monitor. Args that
// aren't a list of texts are said as they were written.
func claudeText(m map[string]any) string {
	s := hookText(m)
	if _, ok := hookArgList(m); !ok && m["args"] != nil {
		s = strings.TrimSpace(s + " " + partText(m["args"]))
	}
	return s
}

// claudeMods are the mods a hooks file names: "modules", JavaScript files
// beside it that Claude Code loads into its own process as it starts.
func claudeMods(doc map[string]any) []ClaudePart {
	var out []ClaudePart
	for _, v := range manifestList(doc["modules"]) {
		out = append(out, ClaudePart{Kind: "mod", Name: partText(v)})
	}
	return out
}

// partText is a value of a manifest as a line says it.
func partText(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// partCommand is the command line of a server or a monitor, the variables it
// is given before it: one of them can be what runs (NODE_OPTIONS).
func partCommand(m map[string]any) string {
	env, _ := m["env"].(map[string]any)
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	s := ""
	for _, k := range keys {
		s += k + "=" + partText(env[k]) + " "
	}
	return strings.TrimSpace(s + claudeText(m))
}

// claudeOwn is what Claude Code alone runs or reads of the plugin at dir,
// but for its hooks, which are read with the others'. man is Claude Code's
// own manifest, servers the MCP servers of the plugin called name, as the
// Library has them.
func (r *repoRead) claudeOwn(dir string, man map[string]any, servers []*Server, sub func(string) string, name string) []ClaudePart {
	ex, _ := man["experimental"].(map[string]any)
	either := func(k string) []any { return append(manifestList(ex[k]), manifestList(man[k])...) }
	var out []ClaudePart
	had := map[ClaudePart]bool{}
	add := func(kind, name, runs string) {
		if p := (ClaudePart{Kind: kind, Name: name, Runs: runs}); !had[p] {
			had[p] = true
			out = append(out, p)
		}
	}
	// docs are the values a manifest's key holds, those of the files it
	// names in their place. One that can't be read here is named itself:
	// Claude Code may still read it.
	docs := func(kind string, vs []any) []any {
		var ds []any
		for _, v := range onceNamed(vs) {
			rel, ok := v.(string)
			if !ok {
				ds = append(ds, v)
				continue
			}
			f, ok := inside(dir, rel)
			if !ok {
				continue
			}
			var d any
			if err := r.decode(f, &d); err == nil {
				ds = append(ds, d)
			} else if !errors.Is(err, fs.ErrNotExist) {
				add(kind, rel, "")
			}
		}
		return ds
	}
	// named are the entries of docs that map a name to what it is, under
	// key or by themselves, sorted by name
	named := func(ds []any, key string, each func(name string, m map[string]any)) {
		for _, d := range ds {
			m, _ := d.(map[string]any)
			if w, ok := m[key].(map[string]any); ok && key != "" {
				m = w
			}
			names := make([]string, 0, len(m))
			for n := range m {
				names = append(names, n)
			}
			slices.Sort(names)
			for _, n := range names {
				if e, ok := m[n].(map[string]any); ok {
					each(n, e)
				}
			}
		}
	}

	// monitors: the manifest's take the place of the default file
	mons := either("monitors")
	if len(mons) == 0 {
		mons = []any{"monitors/monitors.json"}
	}
	for _, d := range docs("monitor", mons) {
		for _, v := range manifestList(d) {
			if m, ok := v.(map[string]any); ok {
				add("monitor", partText(m["name"]), partCommand(m))
			}
		}
	}

	lsp := func(n string, m map[string]any) { add("LSP server", n, partCommand(m)) }
	named(docs("LSP server", append([]any{".lsp.json"}, manifestList(man["lspServers"])...)), "", func(n string, m map[string]any) {
		if n == "lspServers" && m["command"] == nil {
			named([]any{m}, "", lsp) // the key of the manifest, in the file
			return
		}
		lsp(n, m)
	})

	// MCP servers: a bundle Claude Code unpacks and runs, one the Library
	// couldn't take or has another of by the same name, and the command
	// that makes one's headers
	mcps := []any{".mcp.json"}
	for _, v := range manifestList(man["mcpServers"]) {
		if s, ok := v.(string); ok && mcpBundle(s) {
			add("MCP server", s, "")
			continue
		}
		mcps = append(mcps, v)
	}
	first := make(map[string]*Server, len(servers))
	for _, s := range servers {
		if first[s.Name] == nil {
			first[s.Name] = s
		}
	}
	inLibrary := func(n string, m map[string]any) bool {
		ss, _ := serversOf(map[string]any{"mcpServers": map[string]any{n: m}}, sub)
		if len(ss) != 1 {
			return false
		}
		pluginServerEnv(ss[0], name)
		if ss[0].Transport != "stdio" && plStr(m["type"]) == "" && plStr(m["command"]) != "" {
			return false // no type is a command to Claude Code, its url or not
		}
		s := first[ss[0].Name]
		return s != nil && reflect.DeepEqual(s, ss[0])
	}
	named(docs("MCP server", mcps), "mcpServers", func(n string, m map[string]any) {
		if !inLibrary(n, m) {
			runs := partCommand(m)
			if t := plStr(m["type"]); runs == "" || t != "" && t != "stdio" {
				runs = plStr(m["url"])
			}
			add("MCP server", n, runs)
		}
		if h := plStr(m["headersHelper"]); h != "" {
			add("MCP server", n, h)
		}
	})

	// the settings a plugin brings: only these two are taken
	sets := docs("setting", []any{"settings.json"})
	if m, ok := man["settings"].(map[string]any); ok {
		sets = append(sets, m)
	}
	for _, d := range sets {
		m, _ := d.(map[string]any)
		if a := plStr(m["agent"]); a != "" {
			add("setting", "agent", a)
		}
		if l, ok := m["subagentStatusLine"].(map[string]any); ok {
			add("setting", "subagentStatusLine", claudeText(l))
		}
	}

	files := func(kind, folder string, deep int, named []any, exts ...string) {
		rels := []string{folder}
		for _, v := range named {
			if s, ok := v.(string); ok {
				rels = append(rels, s)
			}
		}
		for _, rel := range once(rels) {
			if d, ok := inside(dir, rel); ok {
				for _, f := range r.partFiles(d, exts, deep) {
					if rel, err := filepath.Rel(dir, f); err == nil {
						add(kind, filepath.ToSlash(rel), "")
					}
				}
			}
		}
	}
	files("workflow", "workflows", 4, manifestList(man["workflows"]), ".js", ".mjs", ".cjs", ".ts", ".mts")
	files("program", "bin", 1, nil) // the folder is on PATH, those in it aren't
	files("output style", "output-styles", 4, manifestList(man["outputStyles"]), ".md")
	files("theme", "themes", 4, either("themes"), ".json")
	return out
}

// mcpBundle is whether a manifest names a bundled MCP server: an archive
// Claude Code unpacks, or fetches first, and starts.
func mcpBundle(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.HasSuffix(s, ".mcpb") || strings.HasSuffix(s, ".dxt")
}

// partFiles are the files at p, itself or those in it, deep folders down,
// with one of exts when there are any. A link to a folder is named itself:
// it can lead out of the plugin, or round in a circle.
func (r *repoRead) partFiles(p string, exts []string, deep int) []string {
	r.take(repoEntry)
	fi, err := os.Lstat(p)
	if err != nil {
		return nil
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		if fi, err = os.Stat(p); err != nil {
			return nil
		}
		if fi.IsDir() {
			return []string{p}
		}
	}
	if !fi.IsDir() {
		if len(exts) > 0 && !slices.Contains(exts, strings.ToLower(filepath.Ext(p))) {
			return nil
		}
		return []string{p}
	}
	if deep == 0 {
		return nil
	}
	es, err := r.dir(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range es {
		out = append(out, r.partFiles(filepath.Join(p, e.Name()), exts, deep-1)...)
	}
	return out
}

// claudeView puts what Claude Code alone runs of the installed plugin on its
// row. Read from its files, not from what the install kept: a plugin
// installed by a magpie that dropped these says them too, and what that
// one said of them (Left) is no longer so.
func (v *PluginView) claudeView() {
	r, ok := hooksOfPlugin(v.Plugin)
	if !ok || len(r.claude) == 0 {
		return
	}
	v.Left = slices.DeleteFunc(slices.Clone(v.Left), func(x PluginLeft) bool {
		return !slices.Contains(r.left, x) && (x.Why == noAgentReads ||
			strings.HasPrefix(x.Why, "a hook of type ") && strings.HasSuffix(x.Why, commandsOnly) ||
			strings.HasPrefix(x.Why, noClaudeEvent))
	})
	if v.whole || v.ClaudeNative != "" {
		v.ClaudeOnly = r.claude
		return
	}
	for _, p := range r.claude {
		v.Left = append(v.Left, PluginLeft{What: p.Kind + " " + p.Name, Why: "Claude Code runs it only with the plugin whole, and a part of it was taken out"})
	}
}

const (
	noAgentReads  = "no agent magpie writes to reads it"
	commandsOnly  = "isn't a command: agents take commands only"
	noClaudeEvent = "Claude Code has no event called "
)
