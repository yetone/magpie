package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/skillscan"
)

// A bundle is a Claude Code plugin kept in the library as one item
// (@FakeshadowzZ on X: manage a plugin's subagents, MCP servers, skills
// and hooks together). Its files are copied to <library>/plugins/<name>:
//
//	.claude-plugin/plugin.json   name, version, description, and paths for the parts below
//	skills/<name>/SKILL.md       skills
//	agents/<name>.md             subagents (front matter name, description; the prompt below)
//	hooks/hooks.json             hooks, {"hooks": {"PostToolUse": [{"matcher", "hooks": [{"type": "command", "command"}]}]}}
//	.mcp.json                    MCP servers, {"mcpServers": {...}}
//
// A plugin's parts become ordinary library skills, servers, hooks and
// subagents, each marked with its Bundle, so every agent gets them through
// the code that already writes each kind in that agent's own format, and
// the skills, MCP servers, Hooks and Subagents tabs go on working. The
// bundle records which items are its own and which agents it is given to:
// turning it off takes every part from every agent, turning it on gives
// them back, and removing it takes the parts out of the library. Parts no
// agent here can take (LSP servers, hooks that aren't a command) are
// listed in Left, never silently dropped. Slash commands are Claude
// Code's own, given to it alone (plugin_commands.go).
//
// ${CLAUDE_PLUGIN_ROOT} in a command, argument, header or value, a skill's
// SKILL.md or a subagent's prompt is the bundle's folder;
// ${CLAUDE_PLUGIN_DATA} a folder of its own that stays across updates. A
// hook's program that reads either from its environment is given the
// folder as a literal, and a command server both in its env
// (plugin_env.go).

// Plugin is a plugin the library keeps.
type Plugin struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	// Source is what the user gave to install it (a folder, a repository,
	// a marketplace.json's folder), and Pick the plugin's name in it when
	// that is a marketplace: an update fetches it again from there
	Source string `json:"source,omitempty"`
	Pick   string `json:"pick,omitempty"`
	// Agents are the agents it is given to when it is on
	Agents []string `json:"agents"`
	// Off is set while it is turned off: none of its parts is given to any
	// agent, and Agents are kept for turning it on again
	Off bool `json:"off,omitempty"`
	// the items it made, by name
	Skills    []string `json:"skills,omitempty"`
	MCP       []string `json:"mcp,omitempty"`
	Hooks     []string `json:"hooks,omitempty"`
	Subagents []string `json:"subagents,omitempty"`
	// Skill keys combine the relative source folder and declared name; MCP
	// keys are declared names, each mapping to its installed Library names
	SkillNames map[string][]string `json:"skillNames,omitempty"`
	MCPNames   map[string][]string `json:"mcpNames,omitempty"`
	// Extensions are the Pi extensions a Pi package declares (package.json
	// pi.extensions), as paths in its folder. They are Pi's to load, from
	// the package entry a project giving the plugin to Pi gets (#7267), so
	// magpie writes nothing for them
	Extensions []string `json:"extensions,omitempty"`
	// Commands are its slash commands, given to Claude Code alone as
	// /<plugin>:<name> (plugin_commands.go)
	Commands []PluginCommand `json:"commands,omitempty"`
	// Left are the parts of the plugin magpie doesn't carry, and why
	Left []PluginLeft `json:"left,omitempty"`
	// Installed is when it was installed or last updated
	Installed string `json:"installed,omitempty"`
	// Pending is set while a plugin another computer has, by a source
	// this one fetches it from, hasn't been fetched here yet: it was
	// synced in and the fetch failed (plugin_carry.go). Update tries again
	Pending bool `json:"pending,omitempty"`
	// Hash is the hash of its own files as fetched (pluginHash): a check
	// compares its source's with it (plugin_check.go)
	Hash string `json:"hash,omitempty"`
	// Entry is the hooks and servers its marketplace's entry gave it
	// itself (pluginEntry), which are in none of its files: the check
	// reads them with those
	Entry string `json:"entry,omitempty"`
}

// PluginLeft is a part of a plugin that wasn't carried.
type PluginLeft struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

func (l *Library) plugin(name string) *Plugin {
	for _, b := range l.Plugins {
		if b.Name == name {
			return b
		}
	}
	return nil
}

func pluginsDir() string { return filepath.Join(Dir(), "plugins") }

func pluginDir(name string) string { return filepath.Join(pluginsDir(), name) }

// pluginData is a folder a plugin keeps its own files in, which an update
// of the plugin leaves as it is.
func pluginData(name string) string { return filepath.Join(Dir(), "plugin-data", name) }

// ---- reading a plugin --------------------------------------------------------

// plSkill is a skill found in a plugin's folder.
type plSkill struct {
	name, dir string
}

// plLoaded is a plugin as read from its folder.
type plLoaded struct {
	name, description, version string
	skills                     []plSkill
	servers                    []*Server
	hooks                      []*Hook
	agents                     []*Subagent
	extensions                 []string // a Pi package's, relative to its folder
	commands                   []PluginCommand
	left                       []PluginLeft
	hookArgs                   []argHook    // the hooks with args (plugin_hook_args.go)
	claude                     []ClaudePart // Claude Code's alone (plugin_claude.go)
}

func (p *plLoaded) parts() int {
	return len(p.skills) + len(p.servers) + len(p.hooks) + len(p.agents) + len(p.extensions) + len(p.commands)
}

// piPackageExtensions are the extensions a Pi package declares in
// package.json pi.extensions, as Pi resolves them (package-manager.js): a
// file is itself, a folder its index.ts/index.js or package.json's own
// pi.extensions, else each extension in it; a glob matches files in the
// package; "!" leaves out what matches. A folder that isn't a Pi package, or
// declares none, has none: Pi loads no extensions/ folder of a package with
// a "pi" object that doesn't name it.
func piPackageExtensions(dir string) []string {
	rd := newRepoRead()
	return rd.piPackageExtensions(dir, rd.piPackage(dir))
}

// raw is the package's package.json, nil for a folder that is no Pi
// package.
func (r *repoRead) piPackageExtensions(dir string, raw []byte) []string {
	if raw == nil {
		return nil
	}
	var pkg struct {
		Pi struct {
			Extensions []string `json:"extensions"`
		} `json:"pi"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return nil
	}
	var files []string
	var drops piGlobs
	for _, e := range once(pkg.Pi.Extensions) {
		if r.spent() {
			return nil
		}
		switch {
		case strings.HasPrefix(e, "!") || strings.HasPrefix(e, "-"):
			drops.add(r, e[1:])
		case strings.HasPrefix(e, "+"):
		case piIsPattern(e):
			for _, f := range r.piExpand(dir, e) {
				if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
					files = append(files, f)
				}
			}
		default:
			d, ok := inside(dir, e)
			if !ok {
				continue
			}
			if fi, err := os.Stat(d); err != nil {
				continue
			} else if fi.IsDir() {
				files = append(files, r.piDirEntries(d)...)
			} else {
				files = append(files, d)
			}
		}
	}
	var out []string
	for _, f := range files {
		rel, err := filepath.Rel(dir, f)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		rel = filepath.ToSlash(rel)
		if drops.match(r, rel) {
			continue
		}
		out = append(out, rel)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func readJSONFile(p string) (map[string]any, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(stripBOM(b), &m); err != nil {
		return nil, fmt.Errorf("%s doesn't parse: %w", filepath.Base(p), err)
	}
	return m, nil
}

func stripBOM(b []byte) []byte { return []byte(strings.TrimPrefix(string(b), "\ufeff")) }

func plStr(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// pathsOf is a manifest value naming one path or a list of them.
func pathsOf(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// inside resolves a path a manifest names against the plugin's folder: one
// that leaves it is refused.
func inside(dir, p string) (string, bool) {
	p = filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(p, "./")))
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return p, true
}

var pluginName = lazyre.New(`[^A-Za-z0-9_-]+`)

func pluginSlug(s string) string {
	s = strings.Trim(pluginName.ReplaceAllString(strings.TrimSpace(s), "-"), "-_")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-_")
	}
	return s
}

// isPlugin is whether dir looks like a plugin's folder.
func isPlugin(dir string) bool {
	for _, p := range []string{".claude-plugin/plugin.json", ".codex-plugin/plugin.json", ".antigravity-plugin/plugin.json", "skills", "agents", "commands", "hooks/hooks.json", ".mcp.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
			return true
		}
	}
	return false
}

// readPlugin reads the plugin in dir. over are the fields a marketplace's
// entry gives for it, which a plugin.json overrides; hint is the name the
// marketplace calls it by. Its name is force when that is set (a
// marketplace's name for it, a synced plugin's), else its manifest's,
// else hint: the name is its folder's in the library, and every
// ${CLAUDE_PLUGIN_ROOT} in its parts is replaced with that folder.
func readPlugin(dir, hint, force string, over map[string]any) (*plLoaded, error) {
	return readPluginIn(newRepoRead(), dir, hint, force, over)
}

// serverDocs are the documents a plugin's MCP servers are in: its .mcp.json,
// and the files its manifest names or the servers it holds.
func (r *repoRead) serverDocs(dir string, named any, whole bool, leave func(what, why string)) []map[string]any {
	var docs []map[string]any
	std := filepath.Join(dir, ".mcp.json")
	if m, err := r.json(std); err == nil {
		docs = append(docs, m)
	} else if !errors.Is(err, fs.ErrNotExist) {
		leave(".mcp.json", err.Error())
	}
	for _, v := range onceNamed(manifestList(named)) {
		switch x := v.(type) {
		case string:
			if whole && mcpBundle(x) {
				continue // Claude Code's: claudeOwn names it
			}
			// a manifest naming ./.mcp.json names the file already read
			if d, ok := inside(dir, x); ok && filepath.Clean(d) != std {
				if m, err := r.json(d); err == nil {
					docs = append(docs, m)
				} else {
					leave(x, err.Error())
				}
			}
		case map[string]any:
			docs = append(docs, x)
		}
	}
	return docs
}

// readPluginIn is readPlugin within what is left of rd, which reading a
// marketplace's plugins shares. A plugin that names more than that isn't
// read in part: it has an error.
func readPluginIn(rd *repoRead, dir, hint, force string, over map[string]any) (*plLoaded, error) {
	rd.docs = 0
	man := map[string]any{}
	claudeMan, codexMan := false, false
	var claudeKeys map[string]any // Claude Code's manifest, as it reads it
	if m, err := rd.json(filepath.Join(dir, ".claude-plugin", "plugin.json")); err == nil {
		claudeMan = true
		if m != nil { // "null" is one that says nothing
			man, claudeKeys = m, maps.Clone(m)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// Codex's own manifest (#7255) names the same parts the same way: skills,
	// mcpServers, hooks. Claude Code's fields win where both name one, so a
	// part is carried once. Its hooks are read apart below: they are Codex's.
	var codexHooks any
	if cx, err := rd.json(filepath.Join(dir, ".codex-plugin", "plugin.json")); err == nil {
		codexMan, codexHooks = true, cx["hooks"]
		for k, v := range cx {
			if _, ok := man[k]; !ok && k != "hooks" {
				man[k] = v
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// Antigravity's (#7507) too, with its hooks in the plugin's hooks.json
	// (agyPluginHooks below) and its servers in its mcp_config.json
	ag, _, err := rd.agyManifest(dir)
	if err != nil {
		return nil, err
	}
	for k, v := range ag {
		if _, ok := man[k]; !ok && k != "hooks" {
			man[k] = v
		}
	}
	for k, v := range over {
		if _, ok := man[k]; !ok {
			man[k] = v
		}
	}
	// a Pi package's package.json names it, says what it is and its version
	// where no plugin manifest does: its name holds however the package is
	// fetched (#7267)
	pi := rd.piPackage(dir)
	if pi != nil {
		var pkg map[string]any
		if json.Unmarshal(pi, &pkg) == nil {
			for _, k := range []string{"name", "description", "version"} {
				if _, ok := man[k]; !ok && plStr(pkg[k]) != "" {
					man[k] = pkg[k]
				}
			}
		}
	}
	// a Pi package (package.json with a "pi" object) is one too (#7267):
	// one with only extensions has nothing else here
	if !isPlugin(dir) && len(man) == 0 && pi == nil {
		return nil, fmt.Errorf("no plugin in %s: it has no .claude-plugin/plugin.json, .codex-plugin/plugin.json, skills, agents, hooks, .mcp.json or a Pi package.json", dir)
	}
	name := pluginSlug(force)
	if name == "" {
		name = pluginSlug(plStr(man["name"]))
	}
	if name == "" {
		name = pluginSlug(hint)
	}
	if name == "" {
		name = pluginSlug(filepath.Base(dir))
	}
	if name == "" {
		return nil, errors.New("the plugin has no name")
	}
	p := &plLoaded{name: name, description: strings.Join(strings.Fields(plStr(man["description"])), " "), version: plStr(man["version"]),
		extensions: rd.piPackageExtensions(dir, pi)}
	root, sub := pluginDir(name), pluginSub(name)
	leave := func(what, why string) { p.left = append(p.left, PluginLeft{What: what, Why: why}) }
	// whole is whether Claude Code is given it as its folder (nativeWhole):
	// it then runs what no other agent does (plugin_claude.go)
	whole := claudeMan && len(p.extensions) == 0
	// a file that can't be read here is still Claude Code's to read
	unread := func(kind, file string) {
		if whole {
			p.claude = append(p.claude, ClaudePart{Kind: kind, Name: file})
		}
	}

	// skills
	seen := map[string]bool{}
	for _, rel := range once(append([]string{"skills"}, pathsOf(man["skills"])...)) {
		d, ok := inside(dir, rel)
		if !ok {
			leave("skills "+rel, "the path leaves the plugin's folder")
			continue
		}
		var dirs []string
		if _, ok := rd.meta(d); ok {
			dirs = []string{d}
		} else if es, err := rd.dir(d); err == nil {
			for _, e := range es {
				if c := filepath.Join(d, e.Name()); e.IsDir() || isDirLink(c) {
					if _, ok := rd.meta(c); ok {
						dirs = append(dirs, c)
					}
				}
			}
		}
		for _, sd := range dirs {
			m, _ := rd.meta(sd)
			n := nameFor(filepath.Base(sd), m)
			if n == "" || seen[sd] {
				continue
			}
			seen[sd] = true
			if err := checkName("skill", n); err != nil {
				leave("skill "+n, err.Error())
				continue
			}
			p.skills = append(p.skills, plSkill{name: n, dir: sd})
		}
	}
	sort.Slice(p.skills, func(i, j int) bool { return p.skills[i].name < p.skills[j].name })

	// subagents
	named := make(map[string]bool, len(p.skills))
	for _, s := range p.skills {
		named[s.name] = true
	}
	agentFiles, outside := rd.pluginAgentFiles(dir, man)
	for _, rel := range outside {
		leave("agents "+rel, "the path leaves the plugin's folder")
	}
	for _, f := range agentFiles {
		s, err := readSubagentFile(rd, f, named)
		if err != nil {
			leave("agent "+strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)), err.Error())
			continue
		}
		s.Prompt = sub(s.Prompt)
		p.agents = append(p.agents, s)
	}

	// MCP servers
	for _, doc := range rd.serverDocs(dir, man["mcpServers"], whole, leave) {
		servers, left := serversOf(doc, sub)
		for _, s := range servers {
			pluginServerEnv(s, name)
		}
		p.servers = append(p.servers, servers...)
		p.left = append(p.left, left...)
	}
	// Antigravity reads a plugin's servers from its mcp_config.json. One that
	// the plugin names for Claude Code too is that one.
	if ag != nil {
		if m, err := rd.json(filepath.Join(dir, "mcp_config.json")); err == nil {
			servers, left := serversOf(map[string]any{"mcpServers": m["mcpServers"]}, sub)
			have := make(map[string]bool, len(p.servers))
			for _, s := range p.servers {
				have[s.Name] = true
			}
			for _, s := range servers {
				if have[s.Name] {
					continue
				}
				have[s.Name] = true
				pluginServerEnv(s, name)
				p.servers = append(p.servers, s)
			}
			p.left = append(p.left, left...)
		} else if !errors.Is(err, fs.ErrNotExist) {
			leave("mcp_config.json", err.Error())
		}
	}
	// subagents' tools name this plugin's servers as Claude Code does
	for _, s := range p.agents {
		pluginSubagentTools(s, p, []string{plStr(man["name"]), name})
	}

	// hooks
	// A plugin with Codex's manifest and not Claude Code's is Codex's, and
	// its hooks are read as Codex reads them (codex-rs core-plugins,
	// load_plugin_hooks): the ones its manifest names, else
	// hooks/hooks.json, each as Codex's own and none also as a portable
	// hook. Read both ways, every hook of Nowledge Mem's Codex plugin ran
	// twice in Codex (@x_czyt on X).
	defaultHooks := filepath.Join(dir, "hooks", "hooks.json")
	codexOnly := codexMan && !claudeMan
	if codexOnly && codexHooks == nil {
		if _, err := os.Stat(defaultHooks); err == nil {
			codexHooks = "./hooks/hooks.json"
		}
	}
	var hookDocs []map[string]any
	if codexOnly {
		// read below, as Codex's
	} else if m, err := rd.json(defaultHooks); err == nil {
		hookDocs = append(hookDocs, m)
	} else if !errors.Is(err, fs.ErrNotExist) {
		leave("hooks/hooks.json", err.Error())
		unread("hook", "hooks/hooks.json")
	}
	for _, v := range onceNamed(manifestList(man["hooks"])) {
		switch x := v.(type) {
		case string:
			if d, ok := inside(dir, x); ok {
				if m, err := rd.json(d); err == nil {
					hookDocs = append(hookDocs, m)
				} else if !errors.Is(err, fs.ErrNotExist) {
					leave(x, err.Error())
					unread("hook", x)
				}
			}
		case map[string]any:
			hookDocs = append(hookDocs, x)
		}
	}
	read := &hookRead{}
	for _, doc := range hookDocs {
		hooks, left := plHooksOf(doc, name, root, sub, read)
		p.hooks = append(p.hooks, hooks...)
		p.left = append(p.left, left...)
		if whole {
			p.claude = append(p.claude, claudeMods(doc)...)
		} else if doc["modules"] != nil {
			leave("modules", noAgentReads)
		}
	}
	for _, h := range read.own {
		if whole {
			p.claude = append(p.claude, h.part)
		} else if h.left.What != "" {
			p.left = append(p.left, h.left)
		}
	}
	// the hooks Codex's manifest names (a path, a list of paths or the hooks
	// themselves) are Codex's own, as written: its events and matchers, given
	// to Codex alone
	for _, v := range onceNamed(manifestList(codexHooks)) {
		var doc map[string]any
		switch x := v.(type) {
		case string:
			d, ok := inside(dir, x)
			if !ok {
				leave(x, "the path leaves the plugin's folder")
				continue
			}
			if !codexOnly && filepath.Clean(d) == defaultHooks {
				// Claude Code's manifest has it read as portable hooks
				// already, which Codex is given too: not twice
				continue
			}
			m, err := rd.json(d)
			if err != nil {
				leave(x, err.Error())
				continue
			}
			doc = m
		case map[string]any:
			doc = x
		}
		if doc == nil {
			continue
		}
		hooks, left := plHooksOfAgent(doc, name, root, sub, read, "codex")
		p.hooks = append(p.hooks, hooks...)
		p.left = append(p.left, left...)
	}
	if ag != nil || rd.agyHooked(dir) {
		if m, err := rd.json(filepath.Join(dir, "hooks.json")); err == nil {
			hooks, left := agyPluginHooks(m, name, root, sub, read)
			p.hooks = append(p.hooks, hooks...)
			p.left = append(p.left, left...)
		} else if !errors.Is(err, fs.ErrNotExist) {
			leave("hooks.json", err.Error())
		}
	}
	p.hookArgs = read.args

	// slash commands, Claude Code's alone (plugin_commands.go), named
	// under the manifest's name as Claude Code names them
	ns := plStr(man["name"])
	if ns == "" {
		ns = name
	}
	p.commands = rd.pluginCommands(dir, ns, man, leave)

	// what Claude Code alone takes, from the plugin whole, and what no agent
	// here does
	if whole {
		p.claude = append(p.claude, rd.claudeOwn(dir, claudeKeys, p.servers, sub, name)...)
		said := map[ClaudePart]bool{} // a file read twice says it once
		p.claude = slices.DeleteFunc(p.claude, func(x ClaudePart) bool {
			twice := said[x]
			said[x] = true
			return twice
		})
	}
	for _, k := range []string{"lspServers", "outputStyles", "themes", "monitors"} {
		if man[k] != nil && (!whole || claudeKeys[k] == nil) {
			leave(k, noAgentReads)
		}
	}
	// and what Antigravity would run of it that magpie shows no switch for:
	// the copy it is given has none of these (agyStage)
	if agySidecars(dir) {
		leave("sidecars", "programs Antigravity keeps running in the background: magpie gives it none")
	}
	if ag != nil {
		for _, f := range []string{"agents.json", "rules.json", "skills.json", "auth.json", "remote_auth.json"} {
			if isFile(filepath.Join(dir, f)) {
				leave(f, "Antigravity's own file, which magpie doesn't read")
			}
		}
	} else if isFile(filepath.Join(dir, "mcp_config.json")) {
		leave("mcp_config.json", "read only of a plugin made for Antigravity, with a plugin.json beside it")
	}
	if !rd.take(int64(len(p.left)+len(p.claude)) * repoPart) {
		return nil, errRepoMuch
	}
	return p, nil
}

// pluginAgentFiles are the Markdown files a plugin at dir has its subagents
// in: those of its agents folder and those its manifest names, a file or a
// folder of them. outside are the paths that leave the plugin's folder.
func (r *repoRead) pluginAgentFiles(dir string, man map[string]any) (files, outside []string) {
	for _, rel := range once(append([]string{"agents"}, pathsOf(man["agents"])...)) {
		d, ok := inside(dir, rel)
		if !ok {
			outside = append(outside, rel)
			continue
		}
		if fi, err := os.Stat(d); err == nil && !fi.IsDir() {
			files = append(files, d)
		} else if es, err := r.dir(d); err == nil {
			for _, e := range es {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
					files = append(files, filepath.Join(d, e.Name()))
				}
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files), outside
}

// manifestList is a manifest value that is one thing or a list of them.
func manifestList(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	}
	return []any{v}
}

func isDirLink(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

var (
	subagentSlugRe = lazyre.New(`[^a-z0-9]+`)
	quoteRootRe    = lazyre.New(`(["']?)(\$\{CLAUDE_PLUGIN_ROOT\}|\$CLAUDE_PLUGIN_ROOT)([^\s"']*)`)
)

// subagentName is the name a subagent goes by in every agent: lowercase
// letters, digits and -.
func subagentName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(subagentSlugRe.ReplaceAllString(s, "-"), "-")
	if len(s) > 50 {
		s = strings.Trim(s[:50], "-")
	}
	return s
}

// splitFront is a Markdown file's YAML front matter and what follows it.
func splitFront(b []byte) (map[string]any, string) {
	s := strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return nil, s
	}
	front, body, ok := strings.Cut(rest, "\n---")
	if !ok || len(front) > frontMost {
		return nil, s
	}
	body = strings.TrimPrefix(body, "\n")
	var m map[string]any
	if yaml.Unmarshal([]byte(front), &m) != nil {
		return nil, s
	}
	return m, body
}

// readSubagentFile reads one of a plugin's subagents. skills are the names
// of the skills the plugin brought.
func readSubagentFile(rd *repoRead, f string, skills map[string]bool) (*Subagent, error) {
	b, err := rd.file(f, maxSubagentFile)
	if err != nil {
		return nil, err
	}
	if own, _, _ := frontText(b); !rd.take(int64(8 * len(own))) {
		return nil, errRepoMuch
	}
	front, body := splitFront(b)
	name := subagentName(plStr(front["name"]))
	if name == "" {
		name = subagentName(strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)))
	}
	s := &Subagent{
		Name:        name,
		Description: strings.Join(strings.Fields(plStr(front["description"])), " "),
		Prompt:      strings.TrimRight(strings.ReplaceAll(body, "\r\n", "\n"), " \n\t"),
		Agents:      []string{},
	}
	// the skills it names that this plugin brought
	var named []string
	switch x := front["skills"].(type) {
	case string:
		named = strings.Split(x, ",")
	case []any:
		for _, e := range x {
			named = append(named, plStr(e))
		}
	}
	for _, n := range named {
		n = strings.TrimSpace(n)
		if i := strings.LastIndex(n, ":"); i >= 0 {
			n = n[i+1:]
		}
		if skills[n] {
			s.Skills = append(s.Skills, n)
		}
	}
	s.rawTools, s.rawDeny = toolList(front["tools"]), toolList(front["disallowedTools"])
	if err := s.check(); err != nil {
		return nil, err
	}
	return s, nil
}

// serversOf reads a .mcp.json: {"mcpServers": {...}} or the map itself.
func serversOf(doc map[string]any, sub func(string) string) ([]*Server, []PluginLeft) {
	m, _ := doc["mcpServers"].(map[string]any)
	if m == nil {
		m = doc
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	var out []*Server
	var left []PluginLeft
	for _, k := range names {
		e, ok := m[k].(map[string]any)
		if !ok {
			continue
		}
		if plStr(e["url"]) == "" && plStr(e["serverUrl"]) != "" {
			e["url"] = e["serverUrl"] // as Antigravity's mcp_config.json names it
		}
		s := &Server{Name: pluginSlug(k), Agents: []string{}}
		switch typ := plStr(e["type"]); {
		case typ == "sse":
			s.Transport = "sse"
		case typ == "http" || typ == "streamable-http" || (typ == "" && plStr(e["url"]) != ""):
			s.Transport = "http"
		case typ == "" || typ == "stdio":
			s.Transport = "stdio"
		default:
			left = append(left, PluginLeft{What: "MCP server " + k, Why: "a server of type " + typ + " isn't one agents take"})
			continue
		}
		s.Command, s.URL = sub(plStr(e["command"])), sub(plStr(e["url"]))
		if a, ok := e["args"].([]any); ok {
			for _, x := range a {
				s.Args = append(s.Args, sub(fmt.Sprint(x)))
			}
		}
		strMap := func(v any) map[string]string {
			mm, _ := v.(map[string]any)
			if len(mm) == 0 {
				return nil
			}
			out := map[string]string{}
			for k, x := range mm {
				out[k] = sub(fmt.Sprint(x))
			}
			return out
		}
		s.Env, s.Headers = strMap(e["env"]), strMap(e["headers"])
		// a Codex plugin's .mcp.json is in Codex's own config's shape
		// (codex-rs codex-mcp plugin_config), its headers http_headers:
		// Nowledge Mem's names the app it serves (APP: Codex)
		for h, v := range strMap(e["http_headers"]) {
			if s.Headers == nil {
				s.Headers = map[string]string{}
			}
			if _, ok := s.Headers[h]; !ok {
				s.Headers[h] = v
			}
		}
		if err := s.check(); err != nil {
			left = append(left, PluginLeft{What: "MCP server " + k, Why: err.Error()})
			continue
		}
		out = append(out, s)
	}
	return out, left
}

// claudeEvents are Claude Code's hook events that a portable event of
// the library's stands for.
var claudeEvents = map[string]string{"Stop": "turn-end", "PostToolUse": "after-tool", "PreToolUse": "before-tool",
	"UserPromptSubmit": "prompt", "SessionStart": "session-start"}

// toolKind is a Claude Code tool matcher as a portable kind of tool, or
// "" when it names others.
func toolKind(m string) (string, bool) {
	if m == "" || m == "*" {
		return "", true
	}
	set := map[string]bool{}
	for _, x := range strings.Split(m, "|") {
		set[strings.TrimSpace(x)] = true
	}
	switch {
	case len(set) == 1 && set["Bash"]:
		return "shell", true
	case (len(set) == 2 && set["Edit"] && set["Write"]) || (len(set) == 3 && set["Edit"] && set["Write"] && set["MultiEdit"]):
		return "edit", true
	}
	return "", false
}

// plHooksOf reads a hooks.json: {"hooks": {Event: [...]}} or the map itself.
// A hook whose event and matcher are another agent's the same moment too
// is the portable one; any other is given to Claude Code alone, as
// written.
func plHooksOf(doc map[string]any, bundle, root string, sub func(string) string, r *hookRead) ([]*Hook, []PluginLeft) {
	return plHooksOfAgent(doc, bundle, root, sub, r, "")
}

// plHooksOfAgent is plHooksOf for a hooks file one agent's own manifest
// names: agent is that agent ("codex"), and each hook keeps its event and
// matcher as the file wrote them, as that agent's own event, which no other
// agent is given. "" is the portable reading.
func plHooksOfAgent(doc map[string]any, bundle, root string, sub func(string) string, r *hookRead, agent string) ([]*Hook, []PluginLeft) {
	m, _ := doc["hooks"].(map[string]any)
	if m == nil {
		m = doc
	}
	events := make([]string, 0, len(m))
	for k := range m {
		events = append(events, k)
	}
	sort.Strings(events)
	var out []*Hook
	var left []PluginLeft
	for _, ev := range events {
		groups, _ := m[ev].([]any)
		for _, g := range groups {
			gm, _ := g.(map[string]any)
			if gm == nil {
				continue
			}
			matcher := plStr(gm["matcher"])
			hs, _ := gm["hooks"].([]any)
			for _, h := range hs {
				hm, _ := h.(map[string]any)
				if hm == nil {
					continue
				}
				if t := plStr(hm["type"]); t != "" && t != "command" {
					x := PluginLeft{What: ev + " hook", Why: "a hook of type " + t + " " + commandsOnly}
					if agent == "" {
						r.own = append(r.own, ownHook{claudeHook(ev, matcher, hm), x})
					} else {
						left = append(left, x)
					}
					continue
				}
				raw := plStr(hm["command"])
				if w := plStr(hm["commandWindows"]); agent == "codex" && cmdOS == "windows" && w != "" {
					// Codex runs a hook's commandWindows on Windows
					// (codex-rs hooks discovery), and the library's
					// hook has one command: the one Codex would run here
					raw = w
				}
				cmd := sub(quoteRoot(pluginEnvRefs(raw, bundle), root))
				if cmd == "" {
					continue
				}
				r.n++
				x := &Hook{Name: hookName(bundle, r.n), Description: "From plugin " + bundle, Command: cmd, Agents: []string{}}
				if t, ok := hm["timeout"].(float64); ok && t > 0 && t <= 86400 {
					x.Timeout = int(t)
				}
				if agent == "codex" {
					if !slices.Contains(codexHookSpec("").native, ev) {
						left = append(left, PluginLeft{What: ev + " hook", Why: "Codex has no event called " + ev})
						r.n--
						continue
					}
					x.Event, x.Matcher = "codex:"+ev, matcher
				} else if portable, ok := claudeEvents[ev]; ok {
					k, tools := toolKind(matcher)
					if slices.Contains(toolEvents, portable) && tools {
						x.Event, x.Matcher = portable, k
					} else if !slices.Contains(toolEvents, portable) && matcher == "" {
						x.Event = portable
					}
				}
				if x.Event == "" && agent == "" {
					if !slices.Contains(claudeHookEvents, ev) {
						// a newer Claude Code may
						r.own = append(r.own, ownHook{claudeHook(ev, matcher, hm), PluginLeft{What: ev + " hook", Why: noClaudeEvent + ev}})
						r.n--
						continue
					}
					x.Event, x.Matcher = "claude:"+ev, matcher
				}
				if err := x.check(); err != nil {
					left = append(left, PluginLeft{What: ev + " hook", Why: err.Error()})
					if agent == "" {
						r.own = append(r.own, ownHook{part: claudeHook(ev, matcher, hm)})
					}
					r.n--
					continue
				}
				if why, ok := r.hookArgs(x, hm, raw, bundle, nil); !ok {
					// its number stays its own: the hooks after it
					// keep their names
					left = append(left, PluginLeft{What: ev + " hook", Why: why})
					if agent == "" {
						r.own = append(r.own, ownHook{part: claudeHook(ev, matcher, hm)})
					}
					continue
				}
				out = append(out, x)
			}
		}
	}
	return out, left
}

// agyPluginHooks reads an Antigravity plugin's hooks.json, the only file
// agy reads a plugin's hooks from (agy 1.5.14; hooks/hooks.json is
// Claude Code's): named hooks, each {"enabled"?, Event: [...]}, a tool
// event's entries {"matcher", "hooks": [...]} and every other's the
// handlers themselves, {"type": "command", "command", "timeout"}. Each
// handler is a hook of Antigravity's own event, as written, which only a
// project's .agents/hooks.json (agyHookSpec) and the plugin installed whole
// (agyOwnHooks) are given. Its command ran in the plugin's folder, so it is
// run there: a workspace's hooks run in .agents. A named hook turned off is
// left out.
func agyPluginHooks(doc map[string]any, bundle, root string, sub func(string) string, r *hookRead) ([]*Hook, []PluginLeft) {
	native := agyHookSpec("").native
	var out []*Hook
	var left []PluginLeft
	add := func(ev, matcher string, h any) {
		hm, _ := h.(map[string]any)
		if hm == nil {
			return
		}
		if t := plStr(hm["type"]); t != "" && t != "command" {
			left = append(left, PluginLeft{What: ev + " hook", Why: "a hook of type " + t + " isn't a command: agents take commands only"})
			return
		}
		cmd := sub(plStr(hm["command"]))
		if cmd == "" {
			return
		}
		run := func(cmd string) string { return agyPluginCmd(cmd, root, pluginData(bundle)) }
		r.n++
		x := &Hook{Name: hookName(bundle, r.n), Description: "From plugin " + bundle, Event: "agy:" + ev, Matcher: matcher,
			Command: run(cmd), Agents: []string{}}
		if t, ok := hm["timeout"].(float64); ok && t > 0 && t <= 86400 {
			x.Timeout = int(t)
		}
		if err := x.check(); err != nil {
			left = append(left, PluginLeft{What: ev + " hook", Why: err.Error()})
			r.n--
			return
		}
		if why, ok := r.hookArgs(x, hm, plStr(hm["command"]), bundle, run); !ok {
			left = append(left, PluginLeft{What: ev + " hook", Why: why})
			return
		}
		out = append(out, x)
	}
	for _, name := range slices.Sorted(maps.Keys(doc)) {
		named, _ := doc[name].(map[string]any)
		if named == nil || named["enabled"] == false {
			continue
		}
		for _, ev := range slices.Sorted(maps.Keys(named)) {
			if ev == "enabled" {
				continue
			}
			if !slices.Contains(native, ev) {
				left = append(left, PluginLeft{What: ev + " hook", Why: "Antigravity has no event called " + ev})
				continue
			}
			list, _ := named[ev].([]any)
			for _, e := range list {
				em, _ := e.(map[string]any)
				if em == nil {
					continue
				}
				if ev == "PreToolUse" || ev == "PostToolUse" {
					hs, _ := em["hooks"].([]any)
					for _, h := range hs {
						add(ev, plStr(em["matcher"]), h)
					}
					continue
				}
				add(ev, "", em)
			}
		}
	}
	return out, left
}

// agyPluginCmd is an Antigravity plugin hook's command as a workspace's
// hooks.json runs it: agy runs it with sh -c (cmd /c on Windows) in the
// plugin's folder, with PLUGIN_ROOT and PLUGIN_DATA set ("They are not
// substituted into command"), and a workspace's in .agents, with neither.
func agyPluginCmd(cmd, root, data string) string {
	if cmdOS == "windows" {
		// cmd /c reads %NAME% before any set runs
		cmd = strings.NewReplacer("%PLUGIN_ROOT%", root, "%PLUGIN_DATA%", data).Replace(cmd)
		return `cd /d "` + root + `" && ` + cmd
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	pre := "cd " + q(root) + " && "
	if strings.Contains(cmd, "PLUGIN_ROOT") || strings.Contains(cmd, "PLUGIN_DATA") {
		pre += "export PLUGIN_ROOT=" + q(root) + " PLUGIN_DATA=" + q(data) + " && "
	}
	return pre + cmd
}

// quoteRoot quotes the plugin's folder where a command names it bare and
// the folder has a space in it, as a plugin's own scripts assume it has
// none.
func quoteRoot(cmd, root string) string {
	if !strings.ContainsAny(root, " \t") {
		return cmd
	}
	return quoteRootRe.ReplaceAllStringFunc(cmd, func(s string) string {
		if s[0] == '"' || s[0] == '\'' {
			return s
		}
		return `"` + s + `"`
	})
}

func hookName(bundle string, n int) string {
	b := bundle
	if len(b) > 40 {
		b = b[:40]
	}
	return fmt.Sprintf("%s-%d", b, n)
}

// ---- finding plugins ---------------------------------------------------------

// PluginCandidate is a plugin found at what the user gave.
type PluginCandidate struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Skills      int    `json:"skills"`
	MCP         int    `json:"mcp"`
	Hooks       int    `json:"hooks"`
	Subagents   int    `json:"subagents"`
	Extensions  int    `json:"extensions,omitempty"`
	Commands    int    `json:"commands,omitempty"`
	// Remote: it is fetched from another repository when installed, so
	// its parts aren't counted
	Remote bool `json:"remote,omitempty"`
	// Have: the library has it already
	Have bool         `json:"have,omitempty"`
	Left []PluginLeft `json:"left,omitempty"`
	// ClaudeOnly is what Claude Code alone runs of it (plugin_claude.go)
	ClaudeOnly []ClaudePart `json:"claudeOnly,omitempty"`
	// Scan is the plugin check of its files (plugin_scan.go), when they
	// are here to read
	Scan *skillscan.Report `json:"scan,omitempty"`
	// where it is, in the probe's folder
	dir  string
	over map[string]any
	src  *Source // another repository, for a marketplace's entry that names one
	path string  // its folder in that repository
}

// PluginProbe is what was found at an address.
type PluginProbe struct {
	Source      string            `json:"source"`
	Marketplace string            `json:"marketplace,omitempty"` // its name, when there are several
	Candidates  []PluginCandidate `json:"candidates"`
	root        string
}

// resolvePluginRoot is the folder a plugin or a marketplace is in, for
// what the user gave: a folder, a plugin.json or marketplace.json in one,
// or a git repository. tmp is a download that is the caller's to remove.
func resolvePluginRoot(input string) (root, tmp string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errors.New("paste a plugin's folder, or a GitHub or git repository's link")
	}
	if strings.HasPrefix(input, "-") {
		return "", "", errors.New("an address can't start with -")
	}
	if dir := expand(input); filepath.IsAbs(dir) {
		fi, err := os.Stat(dir)
		if err != nil {
			return "", "", fmt.Errorf("%s isn't a folder", input)
		}
		if !fi.IsDir() {
			// .claude-plugin/marketplace.json or plugin.json
			dir = filepath.Dir(dir)
			if filepath.Base(dir) == ".claude-plugin" || filepath.Base(dir) == ".codex-plugin" {
				dir = filepath.Dir(dir)
			} else if filepath.Base(dir) == "plugins" && filepath.Base(filepath.Dir(dir)) == ".agents" {
				// Codex's .agents/plugins/marketplace.json
				dir = filepath.Dir(filepath.Dir(dir))
			}
		}
		return dir, "", nil
	}
	root, tmp, _, _, err = fetchSourceRoot(input)
	if err != nil {
		return "", "", err
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		os.RemoveAll(tmp)
		return "", "", fmt.Errorf("%s isn't a folder", input)
	}
	return root, tmp, nil
}

// fetchSourceRoot downloads the GitHub or git repository input names, whole,
// and gives back the folder or file in it the link points to, the download
// to remove after, and the repository with the path in it. A git
// repository too big to fetch whole is fetched only for that folder;
// skillsOnly is a GitHub one of which only the skills' folders were
// (fetchFolder).
func fetchSourceRoot(input string) (root, tmp string, src Source, skillsOnly bool, err error) {
	sweepStaleDownloads()
	src, ok := githubSource(input)
	if !ok {
		if src, ok, err = gitSource(input); err != nil {
			return "", "", Source{}, false, err
		} else if !ok {
			return "", "", Source{}, false, errors.New("that's neither a git repository's link (GitHub, GitLab or another host) nor a folder's full path")
		}
	}
	path := src.Path
	src.Path = ""
	tmp, skillsOnly, err = fetchFolder(src, path)
	if err != nil {
		return "", "", Source{}, false, userLeftOut(input, err)
	}
	src.Path = path
	if path == "" {
		return tmp, tmp, src, skillsOnly, nil
	}
	sub, ok := inside(tmp, path)
	if _, err := os.Stat(sub); !ok || err != nil {
		os.RemoveAll(tmp)
		return "", "", Source{}, false, fmt.Errorf("%s has no folder %s", src.Repo, path)
	}
	return sub, tmp, src, skillsOnly, nil
}

// rootName is the name a plugin at root goes by when nothing in it names it:
// its folder's, or, for the top of a repository downloaded into tmp, the
// repository's (#7269). The download's folder is a new temp name on every
// fetch, and a bundle named after it was a second bundle on each update.
func rootName(input, root, tmp string) string {
	if tmp == "" || filepath.Clean(root) != filepath.Clean(tmp) {
		return filepath.Base(root)
	}
	repo := ""
	if src, ok := githubSource(input); ok {
		repo = src.Repo
	} else if src, ok, err := gitSource(input); ok && err == nil {
		repo = src.Repo
		if u, err := url.Parse(repo); err == nil && u.Scheme != "" {
			repo = u.Path
		} else if _, after, ok := strings.Cut(repo, ":"); ok {
			repo = after // user@host:group/repo.git
		}
	}
	parts := strings.FieldsFunc(repo, func(r rune) bool { return r == '/' || r == '\\' })
	for i := len(parts) - 1; i >= 0; i-- {
		if n := strings.TrimSuffix(parts[i], ".git"); n != "" {
			return n
		}
	}
	return ""
}

// findPlugins reads the plugins at root: a marketplace's entries, or the
// one plugin there, which goes by hint when nothing in it names it.
func findPlugins(root, hint string) (*PluginProbe, error) {
	p := &PluginProbe{root: root, Candidates: []PluginCandidate{}}
	rd := newRepoRead()
	mk, err := rd.market(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	if err != nil {
		return nil, err
	}
	// Codex's marketplace (codex plugin marketplace add): the plugins Codex
	// installs from the repository, each a folder with Codex's manifest.
	// Nowledge Mem's Codex docs name its repository, whose Claude Code
	// marketplace lists the Claude Code plugin under the same name (@x_czyt
	// on X)
	cx, err := rd.market(filepath.Join(root, ".agents", "plugins", "marketplace.json"))
	if err != nil {
		return nil, err
	}
	if mk == nil && cx == nil {
		pl, err := readPlugin(root, hint, "", nil)
		if err != nil {
			return nil, err
		}
		p.Candidates = append(p.Candidates, candidateOf(pl, root, nil))
		return p, nil
	}
	if mk != nil {
		p.Marketplace = plStr(mk["name"])
		pluginRoot := ""
		if md, ok := mk["metadata"].(map[string]any); ok {
			pluginRoot = plStr(md["pluginRoot"])
		}
		entries, _ := mk["plugins"].([]any)
		for _, e := range entries {
			em, _ := e.(map[string]any)
			if em == nil || pluginSlug(plStr(em["name"])) == "" {
				continue
			}
			p.Candidates = append(p.Candidates, marketCandidate(rd, root, pluginRoot, pluginSlug(plStr(em["name"])), em))
		}
	} else {
		p.Marketplace = plStr(cx["name"])
	}
	listed := make(map[string]bool, len(p.Candidates))
	for _, c := range p.Candidates {
		listed[c.Name] = true
	}
	entries, _ := cx["plugins"].([]any)
	for _, e := range entries {
		em, _ := e.(map[string]any)
		name := pluginSlug(plStr(em["name"]))
		if name == "" {
			continue
		}
		if pol, _ := em["policy"].(map[string]any); plStr(pol["installation"]) == "NOT_AVAILABLE" {
			continue // Codex doesn't offer it either
		}
		// Codex's plugin of a name Claude Code's marketplace lists too is
		// its own plugin, with its own hooks: both are offered, Codex's as
		// <name>-codex
		if listed[name] {
			name += "-codex"
		}
		listed[name] = true
		// a local source is a folder of the repository's, as Claude Code's
		// string source is
		if src, _ := em["source"].(map[string]any); plStr(src["source"]) == "local" {
			em = maps.Clone(em)
			em["source"] = plStr(src["path"])
		}
		p.Candidates = append(p.Candidates, marketCandidate(rd, root, "", name, em))
	}
	if len(p.Candidates) == 0 {
		return nil, errors.New("the marketplace lists no plugins")
	}
	return p, nil
}

// marketCandidate is a marketplace's entry em, the plugin named name: its
// parts counted when it is in the marketplace's folder (under pluginRoot),
// or where it is fetched from. rd is the reading of all the entries: each
// of thousands can name the same folder.
func marketCandidate(rd *repoRead, root, pluginRoot, name string, em map[string]any) PluginCandidate {
	over := map[string]any{}
	for _, k := range []string{"description", "version", "skills", "agents", "hooks", "mcpServers"} {
		if v, ok := em[k]; ok {
			over[k] = v
		}
	}
	c := PluginCandidate{Name: name, Description: strings.Join(strings.Fields(plStr(em["description"])), " "), Version: plStr(em["version"]), over: over}
	switch s := em["source"].(type) {
	case string:
		d, ok := inside(root, filepath.Join(pluginRoot, s))
		if !ok {
			c.Left = []PluginLeft{{What: c.Name, Why: "its source leaves the marketplace's folder"}}
			break
		}
		rd.take(8 * repoLook)
		if pl, err := readPluginIn(rd, d, c.Name, "", over); err == nil {
			c2 := candidateOf(pl, d, over)
			c2.Name = c.Name
			c = c2
		} else {
			c.Left = []PluginLeft{{What: c.Name, Why: err.Error()}}
		}
		c.dir = d
	case map[string]any:
		src, why := marketSource(s)
		if why != "" {
			c.Left = []PluginLeft{{What: c.Name, Why: why}}
			break
		}
		c.Remote, c.src, c.path = true, &src, plStr(s["path"])
	default:
		c.Left = []PluginLeft{{What: c.Name, Why: "it has no source"}}
	}
	c.over = over
	return c
}

// marketSource is where a marketplace entry's plugin is fetched from.
func marketSource(s map[string]any) (Source, string) {
	ref := plStr(s["ref"])
	switch plStr(s["source"]) {
	case "github":
		repo := plStr(s["repo"])
		if src, ok := githubSource(repo); ok {
			src.Ref = ref
			return src, ""
		}
		return Source{}, "its GitHub repository " + repo + " isn't owner/repo"
	case "url", "git", "git-subdir":
		u := plStr(s["url"])
		if src, ok := githubSource(u); ok {
			src.Ref = ref
			return src, ""
		}
		if src, ok, err := gitSource(u); ok && err == nil {
			src.Ref = ref
			return src, ""
		}
		return Source{}, "its address " + u + " isn't a git repository's"
	}
	return Source{}, "its source of kind " + plStr(s["source"]) + " isn't one magpie fetches"
}

func candidateOf(pl *plLoaded, dir string, over map[string]any) PluginCandidate {
	return PluginCandidate{Name: pl.name, Description: pl.description, Version: pl.version,
		Skills: len(pl.skills), MCP: len(pl.servers), Hooks: len(pl.hooks), Subagents: len(pl.agents), Extensions: len(pl.extensions),
		Commands: len(pl.commands), Left: pl.left, ClaudeOnly: pl.claude, dir: dir, over: over}
}

var pluginProbes = struct {
	m map[string]*PluginProbe
}{m: map[string]*PluginProbe{}}

// ProbePlugins looks for plugins at what the user typed: a plugin's
// folder, a marketplace's (its .claude-plugin/marketplace.json), or a
// repository with either.
func ProbePlugins(input string) (*PluginProbe, error) {
	root, tmp, err := resolvePluginRoot(input)
	if err != nil {
		return nil, err
	}
	p, err := findPlugins(root, rootName(input, root, tmp))
	if err != nil {
		if tmp != "" {
			os.RemoveAll(tmp)
		}
		return nil, err
	}
	p.Source = strings.TrimSpace(input)
	if l, err := load(); err == nil {
		for i := range p.Candidates {
			p.Candidates[i].Have = l.plugin(p.Candidates[i].Name) != nil
		}
	}
	scanPluginCandidates(p)
	if tmp != "" {
		// the install that follows uses this download; it is removed
		// with the probe's life, as a skill's is
		keepProbe("plugin:"+p.Source, &Probe{Source: p.Source, root: root}, tmp)
		showedAll(root)
	}
	return p, nil
}

// ---- installing ----------------------------------------------------------------

// InstallPlugins installs the plugins named (all of them, of one plugin)
// from what the user gave, and gives them to the agents. One the library
// has is replaced by this one, keeping the agents it was given to and
// whether it is on.
func InstallPlugins(input string, names, agents []string) (*Result, error) {
	return InstallPluginsSeen(input, names, agents, "")
}

// InstallPluginsSeen is InstallPlugins asked for with the warnings the
// user was shown (UnseenError).
func InstallPluginsSeen(input string, names, agents []string, seen string) (*Result, error) {
	input = strings.TrimSpace(input)
	p, cleanup, err := pluginProbeFor(input)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return installPlugins(p, input, names, agents, &pluginUpdate{seen: seen})
}

// pluginProbeFor is the probe of input, from the one the page just made when it
// is still kept; cleanup removes a download made here.
func pluginProbeFor(input string) (*PluginProbe, func(), error) {
	if dir := expand(input); !filepath.IsAbs(dir) {
		probes.Lock()
		e := probes.m["plugin:"+input]
		probes.Unlock()
		if e != nil {
			if _, err := os.Stat(e.tmp); err == nil {
				if p, err := findPlugins(e.p.root, rootName(input, e.p.root, e.tmp)); err == nil {
					p.Source = input
					return p, func() {}, nil
				}
			}
		}
	}
	return fetchPluginProbe(input)
}

// fetchPluginProbe is the probe of input from a new download, never the
// one a probe kept; cleanup removes it.
func fetchPluginProbe(input string) (*PluginProbe, func(), error) {
	root, tmp, err := resolvePluginRoot(input)
	if err != nil {
		return nil, nil, err
	}
	p, err := findPlugins(root, rootName(input, root, tmp))
	if err != nil {
		if tmp != "" {
			os.RemoveAll(tmp)
		}
		return nil, nil, err
	}
	p.Source = input
	return p, func() {
		if tmp != "" {
			os.RemoveAll(tmp)
		}
	}, nil
}

// pluginUpdate is what an update of an installed plugin has beside an
// install, which has seen alone.
type pluginUpdate struct {
	of   *Plugin // nil for an install
	as   string  // the name it keeps, for the one plugin of its source
	seen string  // the new warnings the user was shown (HeldUpdate.Seen)
}

// installPlugins installs the plugins named from what p found at input,
// as an update of the one installed when up has it. An update that brings
// warnings the installed version doesn't have is a *WarnedError, and an
// install of what warns, fetched and not shown to the user, an
// *UnseenError: nothing is written, unless they were seen.
func installPlugins(p *PluginProbe, input string, names, agents []string, up *pluginUpdate) (*Result, error) {
	var picked []PluginCandidate
	switch {
	case len(names) == 0 && len(p.Candidates) == 1:
		picked = p.Candidates
	case len(names) == 0:
		var all []string
		for _, c := range p.Candidates {
			all = append(all, c.Name)
		}
		return nil, fmt.Errorf("%s lists %d plugins (%s): pick the ones to install", p.Marketplace, len(p.Candidates), strings.Join(all, ", "))
	default:
		for _, n := range names {
			i := slices.IndexFunc(p.Candidates, func(c PluginCandidate) bool { return c.Name == n })
			if i < 0 {
				return nil, fmt.Errorf("no plugin called %s there", n)
			}
			picked = append(picked, p.Candidates[i])
		}
	}
	// read each before anything changes: one that can't be read stops the
	// install with nothing written
	type one struct {
		c     PluginCandidate
		pl    *plLoaded
		d     string
		entry string
	}
	var ones []one
	var cleanups []func()
	defer func() {
		for _, f := range cleanups {
			f()
		}
	}()
	// a folder here is the user's own
	shown := filepath.IsAbs(expand(input)) || wasShown(p.root, "")
	un := newUnseen(up.seen)
	for _, c := range picked {
		d := c.dir
		if c.Remote {
			tmp, _, err := fetchFolder(*c.src, c.path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			cleanups = append(cleanups, func() { os.RemoveAll(tmp) })
			var ok bool
			if d, ok = inside(tmp, c.path); !ok {
				return nil, fmt.Errorf("%s: its folder %s leaves its repository", c.Name, c.path)
			}
		}
		// a marketplace's name for it is its folder's: read with it, so
		// its parts name that folder, not the one its manifest's name
		// would have
		force := up.as
		if len(p.Candidates) > 1 || c.Remote {
			force = c.Name
		}
		pl, err := readPlugin(d, c.Name, force, c.over)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.Name, err)
		}
		if pl.parts() == 0 {
			return nil, fmt.Errorf("%s has no skills, MCP servers, hooks, subagents or extensions for Pi magpie can give an agent", pl.name)
		}
		entry := pluginEntry(c.over)
		if up.of != nil {
			if h := heldPlugin(up.of, d, entry); h != nil && h.Seen != up.seen {
				if input == up.of.Source {
					holdPluginUpdate(h)
				}
				return nil, &WarnedError{HeldUpdate: *h, plugin: true}
			}
		} else if err := un.pluginUnseen(input, pl.name, d, entry, c.Remote, shown); err != nil {
			return nil, err
		}
		ones = append(ones, one{c, pl, d, entry})
	}
	if err := un.err(); err != nil {
		return nil, err
	}
	var done, current []string
	var skipped []Problem
	res, err := change(func(l *Library) error {
		done, current, skipped = nil, nil, nil
		for _, o := range ones {
			pick := ""
			if len(p.Candidates) > 1 {
				pick = o.pl.name
			}
			was, wasEntry := "", ""
			if b := l.plugin(o.pl.name); b != nil {
				was, wasEntry = b.Hash, b.Entry
			}
			sk, err := installPlugin(l, o.pl, o.d, input, pick, o.entry, agents)
			if err != nil {
				return fmt.Errorf("%s: %w", o.pl.name, err)
			}
			// fetched again with the files it had: an update that found
			// nothing new says so
			if b := l.plugin(o.pl.name); b != nil && was != "" && b.Hash == was && b.Entry == wasEntry {
				current = append(current, o.pl.name)
			}
			skipped = append(skipped, sk...)
			done = append(done, o.pl.name)
		}
		return nil
	})
	if res != nil {
		res.Installed, res.Skipped, res.Current = done, skipped, current
	}
	if err == nil {
		for _, n := range done {
			forgetPluginCheck(n)
		}
	}
	return res, err
}

// installPlugin puts one plugin in l: its files in the library's folder,
// its parts among the library's items. entry is what its marketplace says
// of it (pluginEntry).
func installPlugin(l *Library, pl *plLoaded, dir, input, pick, entry string, agents []string) ([]Problem, error) {
	old := l.plugin(pl.name)
	var previousSkills, previousServers map[string][]string
	if old != nil && len(old.Skills)+len(old.MCP) > 0 {
		previousSkills, previousServers = maps.Clone(old.SkillNames), maps.Clone(old.MCPNames)
		if previousSkills == nil || previousServers == nil {
			// installed before the names were kept (#8122): which part
			// each name is comes from the installed copy's declarations.
			// A copy that can't be read is what an import again mends, so
			// it goes on as it did before, its parts' project uses lost
			previous, err := readPlugin(pluginDir(old.Name), old.Name, old.Name, nil)
			if err != nil {
				log.Printf("library: plugin %s: the installed copy can't be read (%v), so its parts' project uses aren't kept", old.Name, err)
				previous = &plLoaded{}
			}
			var skillNames, skillKeys, serverNames []string
			for _, s := range previous.skills {
				skillNames = append(skillNames, s.name)
				skillKeys = append(skillKeys, pluginSkillKey(pluginDir(old.Name), s))
			}
			for _, s := range previous.servers {
				serverNames = append(serverNames, s.Name)
			}
			if previousSkills == nil {
				previousSkills = pluginPartNames(skillNames, skillKeys, old.Skills, old.Name, func(n string) bool {
					s := l.skill(n)
					return s != nil && s.Bundle == old.Name
				})
			}
			if previousServers == nil {
				previousServers = pluginPartNames(serverNames, serverNames, old.MCP, old.Name, func(n string) bool {
					s := l.server(n)
					return s != nil && s.Bundle == old.Name
				})
			}
		}
		for key := range previousSkills {
			if !slices.ContainsFunc(pl.skills, func(s plSkill) bool { return pluginSkillKey(dir, s) == key }) {
				delete(previousSkills, key)
			}
		}
		for name := range previousServers {
			if !slices.ContainsFunc(pl.servers, func(s *Server) bool { return s.Name == name }) {
				delete(previousServers, name)
			}
		}
	}
	b := &Plugin{Name: pl.name, Description: pl.description, Version: pl.version, Source: input, Pick: pick,
		Agents: orNone(slices.Compact(slices.Sorted(slices.Values(agents)))), Installed: time.Now().Format(time.RFC3339),
		Extensions: pl.extensions, Commands: pl.commands, Hash: pluginHash(dir), Entry: entry}
	b.SkillNames, b.MCPNames = map[string][]string{}, map[string][]string{}
	if old != nil {
		b.Agents, b.Off = old.Agents, old.Off
		if len(agents) > 0 {
			b.Agents = orNone(slices.Compact(slices.Sorted(slices.Values(agents))))
		}
	}
	// the files first, beside the old ones, and swapped in once copied
	if err := os.MkdirAll(pluginsDir(), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(pluginData(pl.name), 0o755); err != nil {
		return nil, err
	}
	stage := pluginDir(pl.name) + ".new"
	os.RemoveAll(stage)
	if err := copyDir(dir, stage); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	// what the old version made goes, to be made again
	var projectParts []Project
	var groups []SkillGroup
	if old != nil {
		// Replacement keeps uses of parts the new version still has. The
		// removal helpers otherwise forget them as for a part gone for good.
		for _, p := range l.Projects {
			projectParts = append(projectParts, Project{Skills: maps.Clone(p.Skills), Servers: maps.Clone(p.Servers)})
		}
		groups = l.skillGroups()
		removePluginParts(l, old)
	}
	os.RemoveAll(pluginDir(pl.name))
	if err := os.Rename(stage, pluginDir(pl.name)); err != nil {
		os.RemoveAll(stage)
		return nil, err
	}
	root := pluginDir(pl.name)
	// skills are read again from the copy
	rel := func(p string) string { r, _ := filepath.Rel(dir, p); return filepath.Join(root, r) }

	var skipped []Problem
	skip := func(what, why string) {
		b.Left = append(b.Left, PluginLeft{What: what, Why: why})
		skipped = append(skipped, Problem{What: "plugin:" + pl.name, Error: what + ": " + why})
	}
	b.Left = append(b.Left, pl.left...)
	for _, k := range pl.left {
		skipped = append(skipped, Problem{What: "plugin:" + pl.name, Error: k.What + ": " + k.Why})
	}
	// a name another item has is given this plugin's name before it
	free := func(name, key string, previous map[string][]string, taken func(string) bool, ok func(string) bool) (string, bool) {
		names := []string{name, pluginSlug(pl.name) + "-" + name}
		if was := previous[key]; len(was) > 0 {
			names = append([]string{was[0]}, names...)
			previous[key] = was[1:]
		}
		for _, n := range names {
			reserved := false
			for other, was := range previous {
				if other != key && slices.Contains(was, n) {
					reserved = true
					break
				}
			}
			if !reserved && ok(n) && !taken(n) {
				return n, true
			}
		}
		return "", false
	}
	skillNames, serverNames := map[string]string{}, map[string]string{}
	keptSkills, keptServers := map[string]bool{}, map[string]bool{}
	for _, s := range pl.skills {
		key := pluginSkillKey(dir, s)
		was := previousSkills[key]
		n, ok := free(s.name, key, previousSkills, func(n string) bool {
			if l.skill(n) != nil {
				return true
			}
			_, err := os.Lstat(skillDir(n))
			return err == nil
		}, func(n string) bool { return checkName("skill", n) == nil })
		if !ok {
			skip("skill "+s.name, "the library already has one by that name")
			continue
		}
		if err := os.MkdirAll(skillsDir(), 0o755); err != nil {
			return nil, err
		}
		if err := copyDir(rel(s.dir), skillDir(n)); err != nil {
			os.RemoveAll(skillDir(n))
			skip("skill "+s.name, err.Error())
			continue
		}
		if err := pluginSkillText(skillDir(n), pl.name); err != nil {
			os.RemoveAll(skillDir(n))
			skip("skill "+s.name, err.Error())
			continue
		}
		l.Skills = append(l.Skills, &Skill{Name: n, Agents: []string{}, Bundle: pl.name})
		b.Skills = append(b.Skills, n)
		skillNames[s.name] = n
		b.SkillNames[key] = append(b.SkillNames[key], n)
		if len(was) > 0 && n == was[0] {
			keptSkills[n] = true
		}
	}
	for _, s := range pl.servers {
		declared := s.Name
		was := previousServers[s.Name]
		n, ok := free(s.Name, s.Name, previousServers, func(n string) bool { return l.server(n) != nil }, func(n string) bool { return checkName("server", n) == nil })
		if !ok {
			skip("MCP server "+s.Name, "the library already has one by that name")
			continue
		}
		s.Name, s.Bundle = n, pl.name
		l.MCP = append(l.MCP, s)
		b.MCP = append(b.MCP, n)
		b.MCPNames[declared] = append(b.MCPNames[declared], n)
		serverNames[declared] = n
		if len(was) > 0 && n == was[0] {
			keptServers[n] = true
		}
	}
	for _, h := range pl.hooks {
		n, ok := free(h.Name, h.Name, nil, func(n string) bool { return l.hook(n) != nil }, func(n string) bool { return checkName("hook", n) == nil })
		if !ok {
			skip("hook "+h.Name, "the library already has one by that name")
			continue
		}
		h.Name, h.Bundle = n, pl.name
		l.Hooks = append(l.Hooks, h)
		b.Hooks = append(b.Hooks, n)
	}
	for _, s := range pl.agents {
		n, ok := free(s.Name, s.Name, nil, func(n string) bool { return l.subagent(n) != nil }, func(n string) bool { return subagentNameRe.MatchString(n) })
		if !ok {
			skip("subagent "+s.Name, "the library already has one by that name")
			continue
		}
		s.Name, s.Bundle = n, pl.name
		for i, k := range s.Skills {
			if m := skillNames[k]; m != "" {
				s.Skills[i] = m
			}
		}
		// a tool of a server the library took under another name is that
		// name's; of one it didn't take, a name no tool has, as the
		// plugin's own name is in Claude Code without the server
		for _, ts := range [][]SubagentTool{s.Tools, s.Disallowed} {
			for i, t := range ts {
				if t.Server == "" {
					continue
				}
				if n := serverNames[t.Server]; n != "" {
					ts[i].Server = n
				} else {
					ts[i] = SubagentTool{Name: "mcp__" + claudeMCPName("plugin_"+pl.name+"_"+t.Server) + "__" + t.Tool}
				}
			}
		}
		l.Subagents = append(l.Subagents, s)
		b.Subagents = append(b.Subagents, n)
	}
	if len(b.Skills)+len(b.MCP)+len(b.Hooks)+len(b.Subagents)+len(b.Extensions) == 0 {
		os.RemoveAll(pluginDir(pl.name))
		return nil, errors.New("every part of it clashes with the library's own: " + skipped[len(skipped)-1].Error)
	}
	if old != nil {
		for i, p := range l.Projects {
			for n := range keptSkills {
				if agents, ok := projectParts[i].Skills[n]; ok {
					p.Skills[n] = agents
				}
			}
			for n := range keptServers {
				if agents, ok := projectParts[i].Servers[n]; ok {
					p.Servers[n] = agents
				}
			}
		}
		l.SkillGroups = nil
		for _, g := range groups {
			g.Skills = slices.DeleteFunc(g.Skills, func(n string) bool {
				return slices.Contains(old.Skills, n) && !keptSkills[n]
			})
			l.SkillGroups = append(l.SkillGroups, &g)
		}
		l.pruneSkillGroups()
		l.Plugins = slices.DeleteFunc(l.Plugins, func(x *Plugin) bool { return x.Name == old.Name })
	}
	l.Plugins = append(l.Plugins, b)
	sort.Slice(l.Plugins, func(i, j int) bool { return l.Plugins[i].Name < l.Plugins[j].Name })
	l.givePlugin(b)
	return skipped, nil
}

func pluginSkillKey(root string, s plSkill) string {
	rel, _ := filepath.Rel(root, s.dir)
	return filepath.ToSlash(rel) + ":" + s.name
}

// pluginPartNames migrates an old installation's declarations in install order,
// taking each owned member once. Later installs keep these identities explicitly.
func pluginPartNames(declared, keys, members []string, bundle string, owned func(string) bool) map[string][]string {
	names := map[string][]string{}
	used := map[string]bool{}
	counts := map[string]int{}
	for _, name := range declared {
		counts[name]++
	}
	for i, name := range declared {
		if counts[name] > 1 {
			available := 0
			for _, n := range []string{name, pluginSlug(bundle) + "-" + name} {
				if slices.Contains(members, n) && owned(n) {
					available++
				}
			}
			if available != counts[name] {
				// A partial old install cannot identify which duplicate survived
				continue
			}
		}
		for _, n := range []string{name, pluginSlug(bundle) + "-" + name} {
			if !used[n] && slices.Contains(members, n) && owned(n) {
				names[keys[i]] = append(names[keys[i]], n)
				used[n] = true
				break
			}
		}
	}
	return names
}

// givePlugin sets each part's agents from the bundle's: its Agents when
// on, none when off. A part an agent can't take is left out for that
// agent, not given and then refused.
func (l *Library) givePlugin(b *Plugin) {
	agents := b.Agents
	if b.Off {
		agents = nil
	}
	for _, n := range b.Skills {
		if s := l.skill(n); s != nil {
			s.Agents = orNone(slices.Clone(agents))
		}
	}
	for _, n := range b.MCP {
		if s := l.server(n); s != nil {
			s.Agents = orNone(slices.Clone(agents))
		}
	}
	for _, n := range b.Hooks {
		if h := l.hook(n); h != nil {
			h.Agents = orNone(slices.DeleteFunc(slices.Clone(agents), func(a string) bool { return !hookTakes(h, a) }))
		}
	}
	for _, n := range b.Subagents {
		if s := l.subagent(n); s != nil {
			s.Agents = orNone(slices.DeleteFunc(slices.Clone(agents), func(a string) bool {
				base, _, _ := strings.Cut(a, "@wsl:")
				return !slices.Contains(SubagentAgents, base)
			}))
		}
	}
}

// removePluginParts takes out of l every item the bundle made.
func removePluginParts(l *Library, b *Plugin) {
	if l.removed == nil {
		l.removed = map[string]bool{}
	}
	l.removed[b.Name] = true
	stamp := time.Now().Format("2006-01-02_15-04-05.000")
	for _, n := range b.Skills {
		if s := l.skill(n); s != nil && s.Bundle == b.Name {
			_ = removeSkill(l, n, stamp)
		}
	}
	for _, n := range b.MCP {
		if s := l.server(n); s != nil && s.Bundle == b.Name {
			_ = removeServer(l, n)
		}
	}
	l.Hooks = slices.DeleteFunc(l.Hooks, func(h *Hook) bool { return h.Bundle == b.Name && slices.Contains(b.Hooks, h.Name) })
	l.Subagents = slices.DeleteFunc(l.Subagents, func(s *Subagent) bool { return s.Bundle == b.Name && slices.Contains(b.Subagents, s.Name) })
}

// ---- changes -------------------------------------------------------------------

// PluginAgents sets which agents get a plugin's parts. Each part goes only
// to the agents that can take it.
func PluginAgents(name string, agents []string) (*Result, error) {
	for _, a := range agents {
		if err := checkAgent(a); err != nil {
			return nil, err
		}
	}
	return change(func(l *Library) error {
		b := l.plugin(name)
		if b == nil {
			return fmt.Errorf("no plugin called %s", name)
		}
		b.Agents = orNone(slices.Compact(slices.Sorted(slices.Values(agents))))
		l.givePlugin(b)
		return nil
	})
}

// PluginOn turns a plugin on or off: off takes all its parts from every
// agent and keeps them in the library.
func PluginOn(name string, on bool) (*Result, error) {
	return change(func(l *Library) error {
		b := l.plugin(name)
		if b == nil {
			return fmt.Errorf("no plugin called %s", name)
		}
		b.Off = !on
		l.givePlugin(b)
		return nil
	})
}

// RemovePlugin takes a plugin out of the library, every part of it out of
// every agent and its folder out of the library's.
func RemovePlugin(name string) (*Result, error) {
	res, err := change(func(l *Library) error {
		b := l.plugin(name)
		if b == nil {
			return fmt.Errorf("no plugin called %s", name)
		}
		removePluginParts(l, b)
		l.dropProjectPlugin(name)
		l.Plugins = slices.DeleteFunc(l.Plugins, func(x *Plugin) bool { return x.Name == name })
		return nil
	})
	if err == nil {
		os.RemoveAll(pluginDir(name))
		forgetPluginCheck(name)
	}
	return res, err
}

// UpdatePlugin fetches a plugin again from where it came from and
// replaces its parts, keeping the agents it is given to and whether it is
// on. One whose update has new warnings is a *WarnedError
// (plugin_update_check.go).
func UpdatePlugin(name string) (*Result, error) { return UpdatePluginSeen(name, "") }

// UpdatePluginSeen is UpdatePlugin asked for with the new warnings seen,
// as UpdateSkillSeen is.
func UpdatePluginSeen(name, seen string) (*Result, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	b := l.plugin(name)
	if b == nil {
		return nil, fmt.Errorf("no plugin called %s", name)
	}
	if b.Source == "" {
		return nil, fmt.Errorf("%s has no source to fetch again", name)
	}
	return updatePluginFrom(b, b.Source, seen)
}

// updatePluginFrom installs b again from source: its own, or the same
// with a newer release tag (UpgradePlugin), which it is kept by then.
func updatePluginFrom(b *Plugin, source, seen string) (*Result, error) {
	name := b.Name
	var names []string
	if b.Pick != "" {
		names = []string{b.Pick}
	}
	// an update fetches the source again, never the download a probe of it
	// kept: one looked up before a new commit was pushed is that commit's,
	// and the update said it was done while the plugin stayed as it was
	// until magpie restarted (jinpwng on X, a Pi package from git)
	p, cleanup, err := fetchPluginProbe(source)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	// the bundle keeps its name: it is what the projects and agents have it
	// by, and its folder what a project's Pi package entry names (#7269). A
	// name derived again can differ: a bundle named before by its
	// download's temp folder, or a manifest that renamed the plugin.
	if b.Pick == "" && len(p.Candidates) == 1 {
		p.Candidates[0].Name = name
		return installPlugins(p, source, nil, nil, &pluginUpdate{of: b, as: name, seen: seen})
	}
	return installPlugins(p, source, names, nil, &pluginUpdate{of: b, seen: seen})
}

// ---- the page --------------------------------------------------------------

// PluginView is a plugin as the page shows it.
type PluginView struct {
	*Plugin
	// Missing are parts the user took out one by one since
	Missing []string `json:"missing,omitempty"`
	Dir     string   `json:"dir"`
	// ClaudeNative is the id Claude Code loads it under itself, user-wide,
	// while it is given to Claude Code too: magpie gives Claude Code none
	// of its parts (claude_native_overlap.go)
	ClaudeNative string `json:"claudeNative,omitempty"`
	// Native are the agents magpie installed it in as a plugin of their
	// own, whole (plugin_native.go)
	Native []string `json:"native,omitempty"`
	// ClaudeOnly is what Claude Code alone runs of it (plugin_claude.go)
	ClaudeOnly []ClaudePart `json:"claudeOnly,omitempty"`
	// Check is what the last check for updates found of it
	// (plugin_check.go)
	Check *PluginCheck `json:"check,omitempty"`
	// whole is whether an agent with plugins of its own is given it as
	// one (nativeWhole), for PluginTakes
	whole bool
}

func (l *Library) pluginsView() []PluginView {
	out := []PluginView{}
	natives := l.claudeNatives("")
	given := nativeGiven()
	for _, b := range l.Plugins {
		v := PluginView{Plugin: b, Dir: pluginDir(b.Name), Check: lastPluginCheck(b.Name), Native: given[b.Name], whole: l.nativeWhole(b)}
		// of Antigravity's two, only the one it is given to is named
		v.Native = slices.DeleteFunc(v.Native, func(id string) bool {
			return len(nativeIDs(id)) > 1 && !slices.Contains(b.Agents, id)
		})
		if id := natives[b.Name]; slices.Contains(b.Agents, "claude") && !strings.HasSuffix(id, "@"+nativeMarket) {
			// magpie's own install of it is Native's
			v.ClaudeNative = id
		}
		// the parts the user took out one by one aren't listed as its
		c := *b
		c.Skills = slices.DeleteFunc(slices.Clone(b.Skills), func(n string) bool {
			s := l.skill(n)
			gone := s == nil || s.Bundle != b.Name
			if gone {
				v.Missing = append(v.Missing, "skill "+n)
			}
			return gone
		})
		c.MCP = slices.DeleteFunc(slices.Clone(b.MCP), func(n string) bool {
			s := l.server(n)
			gone := s == nil || s.Bundle != b.Name
			if gone {
				v.Missing = append(v.Missing, "MCP server "+n)
			}
			return gone
		})
		c.Hooks = slices.DeleteFunc(slices.Clone(b.Hooks), func(n string) bool {
			h := l.hook(n)
			gone := h == nil || h.Bundle != b.Name
			if gone {
				v.Missing = append(v.Missing, "hook "+n)
			}
			return gone
		})
		c.Subagents = slices.DeleteFunc(slices.Clone(b.Subagents), func(n string) bool {
			s := l.subagent(n)
			gone := s == nil || s.Bundle != b.Name
			if gone {
				v.Missing = append(v.Missing, "subagent "+n)
			}
			return gone
		})
		v.Plugin = &c
		v.claudeView()
		out = append(out, v)
	}
	return out
}
