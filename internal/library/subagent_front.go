package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// The rest of an imported subagent's front matter (chenxiang on Discord:
// OpenCode subagents imported came without their mode and model). A file
// is written for one agent, in its words: OpenCode's mode, model as
// provider/model, temperature and its tools as a map of true and false;
// Claude Code's tools as a list of its tool names, model as an alias, its
// colour. What a file says beside its name and description is kept, each
// key as the file wrote it (Front), with whose file it is (Shape), and is
// written again into that agent's files alone, in Windows and in WSL
// alike. Another agent gets name and description, as it did: OpenCode
// skips a file whose tools are a list, and Gemini CLI one with a key it
// doesn't know.
//
// The model a file names is the subagent's Model (liftModel), the one the
// page's model picker shows and sets, written into every agent's file
// that takes a model where that agent can run it: OpenCode's when the
// config there has its provider, or OpenCode is signed in to it
// (auth.json); Claude Code's when it is one of its aliases (opus, sonnet,
// haiku, fable, inherit) or a claude- id; Codex's when it is Codex's own
// or magpie's (codexModelOK). Any other agent is left without, and runs
// the subagent on the model it picks: an OpenCode subagent whose model it
// can't find fails every call.

// SubagentFront is one key of a subagent's front matter, as its file
// wrote it.
type SubagentFront struct {
	Key  string `json:"key"`
	YAML string `json:"yaml"`
}

// value is what e says.
func (e SubagentFront) value() any {
	var m map[string]any
	if yaml.Unmarshal([]byte(e.YAML), &m) != nil {
		return nil
	}
	return m[e.Key]
}

// openCodeModes are the modes OpenCode reads an agent's file with.
var openCodeModes = []string{"subagent", "primary", "all"}

// frontOwn are the keys of a file magpie writes from what the library
// says, never as the file said them. The model is the subagent's Model,
// the page's model picker (liftModel).
var frontOwn = map[string][]string{
	"claude":   {"name", "description", "model", "skills", "mcpServers", "effort"},
	"opencode": {"name", "description", "model"},
}

// subagentShape is whose file f is, by its front matter: OpenCode's when
// it has a mode, tools as a map or a permission, or is named by its file
// in an agent folder; Claude Code's when it names itself; "" else.
func subagentShape(front map[string]any, f string) string {
	_, mode := front["mode"]
	_, toolMap := front["tools"].(map[string]any)
	_, perm := front["permission"]
	_, named := front["name"]
	switch {
	case mode || toolMap || perm:
		return "opencode"
	case named:
		return "claude"
	}
	switch strings.ToLower(filepath.Base(filepath.Dir(f))) {
	case "agent", "agents":
		return "opencode"
	}
	return ""
}

// frontOf is each key of b's front matter as b wrote it, but those of
// frontOwn[shape] other than its model, which is the subagent's Model
// once liftModel takes it; none for front matter it can't take apart key
// by key (one in flow style, or with two keys on a line).
func frontOf(b []byte, shape string) []SubagentFront {
	if shape == "" {
		return nil
	}
	s := strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n")
	rest, ok := strings.CutPrefix(s, "---\n")
	if !ok {
		return nil
	}
	text, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return nil
	}
	all, _, err := frontKeys(text)
	if err != nil || len(all) == 0 {
		return nil
	}
	return slices.DeleteFunc(all, func(e SubagentFront) bool { return e.Key != "model" && slices.Contains(frontOwn[shape], e.Key) })
}

// frontKeys is each key of the YAML text as it is written there, and the
// keys that don't read as themselves alone (an alias to another key's
// anchor), left out; an error for text it can't take apart key by key.
func frontKeys(text string) (out []SubagentFront, alone []string, err error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, nil, err
	}
	if len(doc.Content) == 0 {
		return nil, nil, nil
	}
	m := doc.Content[0]
	if len(doc.Content) != 1 || m.Kind != yaml.MappingNode || m.Style&yaml.FlowStyle != 0 {
		return nil, nil, errors.New("write it as key: value lines, one key to a line")
	}
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(m.Content); i += 2 {
		k := m.Content[i]
		end := len(lines)
		if i+2 < len(m.Content) {
			end = m.Content[i+2].Line - 1
		}
		start := k.Line - 1
		if k.Kind != yaml.ScalarNode || start < 0 || end <= start || end > len(lines) {
			return nil, nil, errors.New("write it as key: value lines, one key to a line")
		}
		raw := strings.TrimRight(strings.Join(lines[start:end], "\n"), " \t\n")
		e := SubagentFront{Key: k.Value, YAML: raw}
		// each key alone reads as the key it is (an alias to another
		// key's anchor doesn't, and is left out)
		var one map[string]any
		if yaml.Unmarshal([]byte(raw), &one) != nil || len(one) != 1 {
			alone = append(alone, e.Key)
			continue
		}
		if _, ok := one[e.Key]; !ok {
			alone = append(alone, e.Key)
			continue
		}
		out = append(out, e)
	}
	return out, alone, nil
}

// maxSubagentFront is how long the front matter typed on the page may be.
const maxSubagentFront = 20_000

// SubagentFrontOf is the front matter the subagent editor's text says,
// for the agent whose files are in shape's words (chenxiang on Discord:
// an imported subagent's mode and model, edited on the page): each key as
// it is typed, the ones magpie leaves out of the agent's file kept too,
// for the page to name (frontLeft). Empty text is none.
func SubagentFrontOf(text, shape string) ([]SubagentFront, error) {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), " \t\n")
	if strings.TrimSpace(text) == "" {
		return []SubagentFront{}, nil
	}
	if shape != "claude" && shape != "opencode" {
		return nil, fmt.Errorf("front matter is for Claude Code or OpenCode, not %q", shape)
	}
	if len(text) > maxSubagentFront {
		return nil, fmt.Errorf("a subagent's front matter is at most %d bytes", maxSubagentFront)
	}
	// a key twice, which a file can't say
	var m map[string]any
	if err := yaml.Unmarshal([]byte(text), &m); err != nil {
		return nil, fmt.Errorf("front matter: %v", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	out, alone, err := frontKeys(text)
	if err != nil {
		return nil, fmt.Errorf("front matter: %v", err)
	}
	if len(alone) > 0 {
		return nil, fmt.Errorf("front matter: %s uses another key's anchor; write its value out", strings.Join(alone, ", "))
	}
	return out, nil
}

// frontFor is s's front matter for an agent whose files are in shape's
// words, none for any other.
func (s *Subagent) frontFor(shape string) []SubagentFront {
	if s.Shape != shape {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(s.Front), func(e SubagentFront) bool {
		return slices.Contains(frontOwn[shape], e.Key) || frontGrants(shape, e)
	})
}

// frontLeft are the keys of s's front matter no file of its agent is
// given, whichever agent it is: those magpie writes from the library,
// and those that give it more than its agent lets it do (frontGrants),
// even typed on the page. A model is the subagent's Model (liftModel);
// one still here is one that couldn't be taken as it.
func (s *Subagent) frontLeft() []string {
	kept := s.frontFor(s.Shape)
	var out []string
	for _, e := range s.Front {
		if !slices.ContainsFunc(kept, func(k SubagentFront) bool { return k.Key == e.Key }) {
			out = append(out, e.Key)
		}
	}
	return out
}

// frontGrants is whether e gives the subagent more than its agent lets
// it do: Claude Code's hooks run the file's commands, and a permissionMode
// but default or plan skips its prompts; OpenCode's permission can allow
// what the user's own config asks first, and its prompt key reads a file
// of this computer's into the prompt ({file:…}). An import, from someone's
// repository as often as not, brings a subagent's words, never these:
// they are left out of every file magpie writes, those of a library
// that has them from an import before this too.
func frontGrants(shape string, e SubagentFront) bool {
	switch shape + ":" + e.Key {
	case "claude:hooks":
		return true
	case "claude:permissionMode":
		v, ok := e.value().(string)
		return !ok || v != "default" && v != "plan"
	case "opencode:permission":
		return allowsAny(e.value())
	case "opencode:prompt":
		return true
	}
	return false
}

// allowsAny is whether v, an OpenCode permission, allows anything: a
// string but ask or deny anywhere in it.
func allowsAny(v any) bool {
	switch v := v.(type) {
	case string:
		return v != "ask" && v != "deny"
	case map[string]any:
		for _, x := range v {
			if allowsAny(x) {
				return true
			}
		}
		return false
	case []any:
		for _, x := range v {
			if allowsAny(x) {
				return true
			}
		}
		return false
	}
	return true
}

// withFront is kv and after it each of front, but a key kv has: magpie's
// own come first and stay.
func withFront(kv [][2]string, front []SubagentFront) [][2]string {
	for _, e := range front {
		if slices.ContainsFunc(kv, func(p [2]string) bool { return p[0] == e.Key }) {
			continue
		}
		kv = append(kv, [2]string{"", e.YAML})
	}
	return kv
}

// claudeModelOK is whether Claude Code runs a subagent's model v: an alias
// of its own, or a Claude model's id.
func claudeModelOK(v string) bool {
	return agent.ClaudeTier(v) || v == "inherit" || strings.HasPrefix(v, "claude-")
}

// codexModelOK is whether Codex's role file is given the subagent's
// model v. Codex runs one of its own names (gpt-5.5) or one of magpie's
// (provider/model, group/<id>), never Claude Code's alias or an OpenCode
// provider's model magpie has no provider for, which an import's front
// matter can name: Codex would fail the subagent, where without a model
// it runs on its lead's.
func codexModelOK(v string) bool {
	if v == "" || claudeModelOK(v) {
		return false
	}
	pid, m, ok := strings.Cut(v, "/")
	if !ok {
		return true
	}
	if pid == "" || m == "" {
		return false
	}
	if pid == "group" || provider.CodexAccountModel(v) {
		return true
	}
	_, err := provider.Find(pid)
	return err == nil
}

// modelYAML is v as a front matter's value: as typed, quoted only when
// YAML would read it as something else.
func modelYAML(v string) string {
	if plainModelRe.MatchString(v) {
		return v
	}
	return yamlStr(v)
}

var plainModelRe = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._/\-]*$`)

// liftModel makes the model s's front matter names its Model, the one the
// page's picker shows and every agent's file is written from (a Claude
// Code alias where Claude Code runs it, a provider's model where OpenCode
// has the provider, Codex's own or magpie's for Codex), and takes it out
// of the front matter: the picker saying "Picked by the agent" beside
// `model: sonnet` was two sources for one value. With typed, the front
// matter's model is the one typed on the page, and is taken over the
// Model sent beside it; otherwise one that differs from Model stays,
// named as not written (frontLeft). One that isn't a model's id stays
// too. It says whether it took one.
func (s *Subagent) liftModel(typed bool) bool {
	i := slices.IndexFunc(s.Front, func(e SubagentFront) bool { return e.Key == "model" })
	if i < 0 {
		return false
	}
	v, _ := s.Front[i].value().(string)
	v = strings.TrimSpace(v)
	if v == "" || len(v) > maxSubagentModel || strings.ContainsFunc(v, unicode.IsSpace) {
		return false
	}
	if s.Model != "" && s.Model != v && !typed {
		return false
	}
	s.Model = v
	s.Front = slices.Delete(slices.Clone(s.Front), i, i+1)
	if len(s.Front) == 0 {
		s.Shape = ""
	}
	return true
}

// TakeFrontModel makes a model the front matter typed on the page names
// the subagent's Model (liftModel).
func (s *Subagent) TakeFrontModel() { s.liftModel(true) }

// openCodeProviders is, read once, the providers the OpenCode of a can run
// a model of: those its config has, under provider or OpenCode 2's
// providers, and those it is signed in to (auth.json under home). A file
// that can't be read gives none of its own: a model left out runs on the
// agent's, one it can't find fails.
func openCodeProviders(a *agent.Agent, home string) func() map[string]bool {
	var got map[string]bool
	open := func(p string) string {
		if a.WSL == "" {
			return p
		}
		o, err := agent.WSLOpen(a, p)
		if err != nil {
			return ""
		}
		return o
	}
	keys := func(raw string) {
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &m) == nil {
			for k := range m {
				got[k] = true
			}
		}
	}
	return func() map[string]bool {
		if got != nil {
			return got
		}
		got = map[string]bool{}
		if cfg := open(a.Path); cfg != "" {
			for _, k := range []string{"provider", "providers"} {
				if raw, ok := edit.GetJSON(cfg, k); ok {
					keys(raw)
				}
			}
		}
		if auth := open(filepath.Join(home, ".local", "share", "opencode", "auth.json")); auth != "" {
			if b, err := os.ReadFile(auth); err == nil {
				keys(string(b))
			}
		}
		return got
	}
}

// openCodeModelOK is whether OpenCode, with the providers has gives,
// runs the model e names.
func openCodeModelOK(v string, has func() map[string]bool) bool {
	p, m, ok := strings.Cut(v, "/")
	return ok && p != "" && m != "" && has()[p]
}
