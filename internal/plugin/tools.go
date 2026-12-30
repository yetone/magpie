package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// Tool is a tool a plugin gives: OpenCode's tool hook ({tool: {name:
// tool({description, args, execute})}}), which magpie offers every agent
// through its plugin tools MCP server (internal/gateway/tools_mcp.go).
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Schema is its arguments as JSON Schema, made in the host from its
	// zod shape
	Schema json.RawMessage `json:"schema,omitempty"`
}

// PluginTools are one plugin's tools.
type PluginTools struct {
	Spec  string `json:"spec"`
	Tools []Tool `json:"tools"`
}

// Tools are the tools the plugins the host loaded give, in plugins.json's
// order, starting the host if need be.
func Tools(ctx context.Context) ([]PluginTools, error) {
	loaded, err := Plugins(ctx)
	if err != nil {
		return nil, err
	}
	var out []PluginTools
	for _, l := range loaded {
		if l.Error == "" && len(l.Tools) > 0 {
			out = append(out, PluginTools{Spec: l.Spec, Tools: l.Tools})
		}
	}
	return out, nil
}

// ToolTimeout is how long a tool may run before its call is answered that
// it took too long: ten minutes, for a tool that drives a desktop or a
// browser. A call the agent gives up on first ends the tool then (its
// ctx.abort). The Library gives the agents a plugin's tools server goes
// to a tool timeout past this one where their config takes one
// (library.pluginCallWait), as most stop at a minute unless told.
var ToolTimeout = 10 * time.Minute

// ToolAnswer is what a tool answered: its text, and the MCP content parts
// it gave (an image, say) when it gave any, its text among them.
type ToolAnswer struct {
	Text    string            `json:"text"`
	Content []json.RawMessage `json:"content,omitempty"`
}

// Parts are the answer as an MCP tools/call result's content: the parts
// the tool gave, else its text.
func (a ToolAnswer) Parts() []any {
	if len(a.Content) == 0 {
		return []any{map[string]any{"type": "text", "text": a.Text}}
	}
	out := make([]any, len(a.Content))
	for i, p := range a.Content {
		out[i] = p
	}
	return out
}

// took is d as the host says it: 300ms, 600s.
func took(d time.Duration) string {
	if d >= time.Second && d%time.Second == 0 {
		return fmt.Sprintf("%ds", d/time.Second)
	}
	return d.String()
}

// SkillsRead is the permission a plugin asks for in its package.json's
// magpie.permissions to have its tools read the Library skills the
// calling agent is given: ctx.skills and ctx.readSkill(name) in the host.
const SkillsRead = "skills:read"

// ToolSkill is a Library skill the agent a tool runs for is given, as a
// tool of a plugin that asks for SkillsRead is told of it.
type ToolSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Source is where it came from: a GitHub URL, a git address or a
	// folder; "" for one made in the Library
	Source string `json:"source"`
	// Manual is its disable-model-invocation
	Manual bool `json:"manual,omitempty"`
	// File is its SKILL.md, which the host reads for ctx.readSkill and
	// never hands the plugin
	File string `json:"file"`
}

// ToolSkills are the Library skills agent ("" for an app magpie can't
// tell) is given, set by the library (library/tool_skills.go), which
// can't be imported here. An error is the skills unknown, never none.
var ToolSkills func(agent string) ([]ToolSkill, error)

type noSkillsKey struct{}

// WithoutSkills is ctx with the tool calls made on it (RunTool) told none
// of the Library's skills, whatever their plugin asked for: why, as the
// tool's ctx.skillsError says it. The gateway's, for a caller it gives no
// skill itself.
func WithoutSkills(ctx context.Context, why string) context.Context {
	return context.WithValue(ctx, noSkillsKey{}, why)
}

// SkillsWithheld is why a tool call on ctx is told no skill
// (WithoutSkills), "" when it may be.
func SkillsWithheld(ctx context.Context) string {
	why, _ := ctx.Value(noSkillsKey{}).(string)
	return why
}

// readsSkills says the loaded plugin spec asked for SkillsRead: only its
// tools' calls read the Library, so no other tool's call pays for it.
func readsSkills(ctx context.Context, spec string) bool {
	loaded, err := Plugins(ctx)
	if err != nil {
		return false
	}
	for _, l := range loaded {
		if l.Spec == spec {
			return l.ReadsSkills
		}
	}
	return false
}

// RunTool runs the plugin spec's tool name with args (a JSON object) in
// the host: what it answered. agent is the agent that called it, as the
// tool's context names it. ctx ending ends the tool. A plugin that asks
// for SkillsRead is given the skills agent is given (ToolSkills) with it,
// or why they couldn't be read or aren't given to this caller
// (WithoutSkills).
func RunTool(ctx context.Context, spec, name string, args json.RawMessage, agent string) (ToolAnswer, error) {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	payload := map[string]any{
		"spec": spec, "name": name, "args": args, "agent": agent,
		"ms": ToolTimeout.Milliseconds(),
	}
	if f := ToolSkills; f != nil && readsSkills(ctx, spec) {
		if why := SkillsWithheld(ctx); why != "" {
			payload["skillsError"] = why
		} else if skills, err := f(agent); err != nil {
			payload["skillsError"] = err.Error()
		} else {
			if skills == nil {
				skills = []ToolSkill{}
			}
			payload["skills"] = skills
		}
	}
	var out ToolAnswer
	err := callWithTimeout(ctx, "tool", payload, &out, ToolTimeout+5*time.Second)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return ToolAnswer{}, fmt.Errorf("%s took longer than %s", name, took(ToolTimeout))
	}
	if err != nil {
		return ToolAnswer{}, err
	}
	return out, nil
}

// toolsPath is where the tools the host last loaded are noted, by plugin:
// the Plugin tools plugin's InUse reads it, which mustn't start the host.
func toolsPath() string { return filepath.Join(settings.Dir(), "plugin-tools.json") }

// ToolsPath is the note ToolsOn reads, which the gateway watches.
func ToolsPath() string { return toolsPath() }

var toolsMu sync.Mutex

// noteTools notes which plugins the host loaded give tools, written whole.
// One that didn't load keeps what was noted of it (keepNoted).
func noteTools(loaded []Loaded) {
	m := map[string][]string{}
	for _, l := range loaded {
		if l.Error != "" || len(l.Tools) == 0 {
			continue
		}
		names := make([]string, 0, len(l.Tools))
		for _, t := range l.Tools {
			names = append(names, t.Name)
		}
		m[l.Spec] = names
	}
	toolsMu.Lock()
	defer toolsMu.Unlock()
	old, err := steady.ReadFile(toolsPath())
	keepNoted(m, old, loaded)
	b, _ := json.MarshalIndent(m, "", "  ")
	if err == nil && strings.TrimSpace(string(old)) == strings.TrimSpace(string(b)) {
		return
	}
	if len(m) == 0 && errors.Is(err, fs.ErrNotExist) {
		return
	}
	defer filememo.Forget() // the gateway follows this note (Written)
	if err := writeWhole(toolsPath(), append(b, '\n')); err != nil {
		log.Printf("plugin tools: noting them: %v", err)
		return
	}
	if f := ToolsNoted; f != nil {
		toolsNoting.Add(1)
		go func() {
			defer toolsNoting.Done()
			f()
		}()
	}
}

// toolsNoting counts the ToolsNoted calls under way: the library's syncs
// write agents' settings, so Settle waits for them before a test's folder
// goes (#7611).
var toolsNoting sync.WaitGroup

// ToolsNoted is called once the note of which plugins give tools has
// changed: the library gives a plugin that gives tools a server of its
// own then (library/plugin_tools.go), which can't be imported here.
var ToolsNoted func()

// ReadList is plugins.json, or an error when it couldn't be read or
// parsed: the plugins installed are then unknown, never none. No file is
// no plugin.
func ReadList() (List, error) {
	b, err := lastgood.Read(listPath(), lastgood.JSON)
	if errors.Is(err, fs.ErrNotExist) {
		return List{}, nil
	}
	if err != nil {
		return List{}, err
	}
	var l List
	if err := json.Unmarshal(b, &l); err != nil {
		return List{}, fmt.Errorf("%s: %w", listPath(), err)
	}
	return l, nil
}

// ToolsOn counts the plugins on in plugins.json that gave tools when the
// host last loaded them. A note that can't be read or parsed is an error:
// not known.
func ToolsOn() (int, error) {
	b, err := steady.ReadFile(toolsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var m map[string][]string
	if err := json.Unmarshal(b, &m); err != nil {
		return 0, fmt.Errorf("%s: %w", toolsPath(), err)
	}
	n := 0
	for _, e := range Load().Plugins {
		if !e.Off && len(m[e.Spec]) > 0 {
			n++
		}
	}
	return n, nil
}

// ToolNames are the tools noted for each plugin, by spec, sorted: what the
// Plugins page shows for a plugin whose host isn't running.
func ToolNames() map[string][]string {
	b, err := steady.ReadFile(toolsPath())
	if err != nil {
		return nil
	}
	var m map[string][]string
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	for _, v := range m {
		sort.Strings(v)
	}
	return m
}
