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

	"github.com/yetone/magpie/internal/lazyre"
)

// A Claude Code plugin's slash commands (#6137, bolin12) are Claude
// Code's own: its commands/ folder of flat .md files, or what the
// manifest's commands names in its place (a file or folder, a list of
// them, or a map of name to {source or content, description,
// argumentHint, model, allowedTools}; code.claude.com/docs/en/plugins-reference).
// Claude Code runs each as /<plugin>:<name>, the plugin being its
// manifest's name, and puts the plugin's folders in for
// ${CLAUDE_PLUGIN_ROOT} and ${CLAUDE_PLUGIN_DATA} anywhere in the file.
//
// magpie gives them to Claude Code alone, user-wide, as Claude Code's own
// commands of a folder: <claude dir>/commands/<plugin>/<name>.md, which
// Claude Code names /<plugin>:<name>, the plugin's own name for it. The
// file goes as the plugin wrote it with the folders put in, so every
// front matter field Claude Code reads keeps working. They are written
// and taken back as the library's own commands are (Applied.Commands,
// syncOwnFiles): while the plugin is on and given to Claude Code, and not
// where Claude Code loads the plugin itself (claude_native_overlap.go).
// A project the plugin is given to doesn't get them, and no other agent
// does: theirs have no plugin's namespace, and $ARGUMENTS[n], allowed-tools
// and the rest are Claude Code's.

// PluginCommand is one of a plugin's slash commands: Name is
// <plugin>:<command>, and the file is File in the plugin's folder, or
// Content when the manifest wrote it.
type PluginCommand struct {
	Name    string `json:"name"`
	File    string `json:"file,omitempty"`
	Content string `json:"content,omitempty"`
}

// pluginCommandName is a name Claude Code's folder of commands takes as
// one file: no folder, no :, no dot first.
var pluginCommandName = lazyre.New(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)

// pluginCommands are the slash commands of the plugin in dir, whose
// commands are named under ns.
func (r *repoRead) pluginCommands(dir, ns string, man map[string]any, leave func(what, why string)) []PluginCommand {
	if !pluginCommandName.MatchString(ns) {
		if _, err := os.Stat(filepath.Join(dir, "commands")); err == nil || man["commands"] != nil {
			leave("slash commands", fmt.Sprintf("the plugin's name %q can't be a folder of Claude Code's commands", ns))
		}
		return nil
	}
	var out []PluginCommand
	had, kept := map[string]bool{}, 0
	add := func(name string, c PluginCommand) {
		switch {
		case !pluginCommandName.MatchString(name):
			leave("slash command "+name, "the name can't be a file of Claude Code's commands")
		case had[name]:
			leave("slash command "+name, "another of the plugin's commands has that name")
		case kept+len(c.Content) > commandsMost:
			leave("slash command "+name, fmt.Sprintf("the commands its manifest writes are over %d MB together", commandsMost>>20))
		default:
			had[name], kept = true, kept+len(c.Content)
			c.Name = ns + ":" + name
			out = append(out, c)
		}
	}
	file := func(p string) {
		rel, _ := filepath.Rel(dir, p)
		add(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)), PluginCommand{File: filepath.ToSlash(rel)})
	}
	fromPath := func(rel string, named bool) {
		p, ok := inside(dir, rel)
		if !ok {
			leave("commands "+rel, "the path leaves the plugin's folder")
			return
		}
		r.take(repoLook)
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			if named {
				leave("commands "+rel, "it isn't in the plugin's folder")
			}
		case !fi.IsDir():
			if strings.EqualFold(filepath.Ext(p), ".md") {
				file(p)
			} else {
				leave("commands "+rel, "a command is a .md file")
			}
		default:
			es, _ := r.dir(p)
			for _, e := range es {
				if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".md") {
					file(filepath.Join(p, e.Name()))
				}
			}
		}
	}
	switch v := man["commands"].(type) {
	case nil:
		fromPath("commands", false)
	case map[string]any:
		// each a name of its own, the file's or the manifest's words
		for _, name := range slices.Sorted(func(yield func(string) bool) {
			for k := range v {
				if !yield(k) {
					return
				}
			}
		}) {
			e, _ := v[name].(map[string]any)
			src, content := plStr(e["source"]), plStr(e["content"])
			if (src == "") == (content == "") {
				leave("slash command "+name, "it needs a source or a content, one of them")
				continue
			}
			body := content
			if src != "" {
				p, ok := inside(dir, src)
				if !ok {
					leave("slash command "+name, "its source leaves the plugin's folder")
					continue
				}
				raw, err := r.file(p, maxSubagentFile)
				if errors.Is(err, fs.ErrNotExist) {
					leave("slash command "+name, "its source isn't in the plugin's folder")
					continue
				} else if err != nil {
					leave("slash command "+name, err.Error())
					continue
				}
				if !hasCommandFields(e) {
					rel, _ := filepath.Rel(dir, p)
					add(name, PluginCommand{File: filepath.ToSlash(rel)})
					continue
				}
				front, _, _ := frontText(raw)
				r.take(int64(8 * len(front)))
				body = string(raw)
			}
			add(name, PluginCommand{Content: string(commandWithFields(body, e))})
		}
	default:
		paths := pathsOf(v)
		if len(paths) == 0 {
			leave("commands", "it names no file or folder")
		}
		for _, rel := range once(paths) {
			fromPath(rel, true)
		}
	}
	return out
}

// commandFields are a manifest's fields of a command, as its front
// matter names them.
var commandFields = [][2]string{{"description", "description"}, {"argumentHint", "argument-hint"}, {"model", "model"}, {"allowedTools", "allowed-tools"}}

func hasCommandFields(e map[string]any) bool {
	return slices.ContainsFunc(commandFields, func(f [2]string) bool { return e[f[0]] != nil })
}

// commandWithFields is body with the manifest's fields over its own front
// matter's.
func commandWithFields(body string, e map[string]any) []byte {
	front, rest := splitFront([]byte(body))
	if front == nil {
		front = map[string]any{}
	}
	for _, f := range commandFields {
		if v := e[f[0]]; v != nil {
			front[f[1]] = v
		}
	}
	var kv [][2]string
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range front {
			if !yield(k) {
				return
			}
		}
	}) {
		// JSON is YAML's flow style: a string, list, number or yes as it was
		j, err := json.Marshal(front[k])
		if err != nil {
			continue
		}
		kv = append(kv, [2]string{k, string(j)})
	}
	return frontmatter(kv, rest)
}

// pluginCommandFiles are the plugins' slash commands Claude Code is given
// here, in its folder of commands dir.
func (l *Library) pluginCommandFiles(dir string, res *Result) []ownFile {
	natives := l.claudeNatives("")
	var out []ownFile
	for _, b := range l.Plugins {
		if b.Off || b.Pending || len(b.Commands) == 0 || !slices.Contains(b.Agents, "claude") || natives[b.Name] != "" {
			continue
		}
		sub := pluginSub(b.Name)
		for _, c := range b.Commands {
			ns, name, _ := strings.Cut(c.Name, ":")
			body := c.Content
			if c.File != "" {
				p, ok := inside(pluginDir(b.Name), c.File)
				raw, err := os.ReadFile(p)
				if !ok || err != nil {
					res.fail("claude", "command:"+c.Name, fmt.Errorf("the plugin %s's command %s can't be read: %v", b.Name, c.File, err))
					continue
				}
				body = string(raw)
			}
			body = sub(body)
			out = append(out, ownFile{name: c.Name, path: filepath.Join(dir, ns, name+".md"), body: func() []byte { return []byte(body) }})
		}
	}
	return out
}
