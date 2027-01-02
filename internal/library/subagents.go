package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// Subagents (#2283) are agents of their own the main agent hands a task
// to: a name, what it is for, its prompt, and the skills and servers it
// works with. One is kept once and written into each agent ticked for it,
// as a file of that agent's own, in its own folder and shape (each read
// from the agent's source or binary):
//
//	Claude Code     <claude dir>/agents/<name>.md      name, description, model, skills, mcpServers, effort; the prompt below
//	Codex           <codex home>/agents/<name>.toml    name, description, model, model_reasoning_effort, developer_instructions
//	OpenCode        <config>/agents/<name>.md          description, mode: subagent, model; named by its file
//	Gemini CLI      ~/.gemini/agents/<name>.md         name, description
//	Qwen Code       <qwen home>/agents/<name>.md       name, description
//	Factory Droid   ~/.factory/droids/<name>.md        name, description, mcpServers
//	Grok Build      <grok home>/agents/<name>.md       name, description
//	Cursor          ~/.cursor/agents/<name>.md         name, description
//	Copilot CLI     <copilot home>/agents/<name>.agent.md  name, description
//	ZCode           <zcode storage>/agents/<name>.md   name, description
//
// Only Claude Code takes a subagent's skills, and only Claude Code and
// Droid its servers by name; every other agent's subagents use whatever
// the agent has (the page says so). Codex is given a subagent's model
// (luckymanjc on Discord): its role file is a config layer whose model is
// laid over the one the lead names in spawn_agent (codex-rs
// core/src/agent/child_config.rs, apply_spawn_agent_role after
// apply_requested_spawn_agent_model_overrides), so the subagent's
// requests carry it. Claude Code and OpenCode are given it too, where
// they can run it (codexModelOK, claudeModelOK, openCodeModelOK): it is
// the model an imported file's front matter named as well, one value for
// the page's picker and the file (liftModel). Every other agent's
// subagent runs on the model that agent picks for it (the page says so).
// A subagent's reasoning effort
// (xuanbo1889245 on X) goes to Claude Code, as its agent file's effort
// (low, medium, high, xhigh, max or a number, in its agent frontmatter
// schema), and to Codex, as the role's model_reasoning_effort, which
// role.rs's AgentRoleOverrides puts over the spawn's and tells the lead
// can't be changed. Grok Build checks an agent file's effort (minimal and
// none fail the file), but a run with one as its agent sent no effort of it,
// so it is given none until that is seen to work (#7465); OpenCode, Droid,
// Gemini CLI, Qwen Code, Cursor (whose reader takes name, description,
// model, readonly, background and tools) and Copilot CLI read no effort
// from a subagent's file. What magpie wrote is recorded file
// by file with its hash (Applied.Subagents): a file still as magpie wrote
// it is magpie's to rewrite or remove, one the user changed is theirs from
// then on, and a file by that name magpie didn't write is never touched.

// Subagent is one the agents ticked for it are given.
type Subagent struct {
	Name        string `json:"name"`
	Bundle      string `json:"bundle,omitempty"` // the plugin it came with (plugin.go)
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	// Model is the model or routing group the subagent runs on, as the
	// agent names it; "" leaves it to the agent
	Model string `json:"model,omitempty"`
	// Effort is the reasoning effort it runs at, one of SubagentEfforts;
	// "" leaves it to the agent
	Effort string   `json:"effort,omitempty"`
	Skills []string `json:"skills,omitempty"`
	MCP    []string `json:"mcp,omitempty"`
	// Tools and Disallowed are a plugin subagent's tools: and
	// disallowedTools: lines (#6137), the tools it may use and those it
	// may not, given to Claude Code alone (subagent_tools.go)
	Tools      []SubagentTool `json:"tools,omitempty"`
	Disallowed []SubagentTool `json:"disallowedTools,omitempty"`
	Agents     []string       `json:"agents"`
	// tools and deny are Tools and Disallowed as the agent written to
	// names them (renderSubagent)
	tools, deny []string
	// rawTools and rawDeny are the lines as the plugin wrote them, until
	// its servers are read (pluginSubagentTools)
	rawTools, rawDeny []string
	// From is the file it was imported from, its Path the file's in the
	// repository, and FromHash what it said then (subagent_import.go)
	From     *Source `json:"from,omitempty"`
	FromHash string  `json:"fromHash,omitempty"`
	// Front is the rest of that file's front matter, each key as written
	// there, and Shape whose file it is, "claude" or "opencode": written
	// into that agent's files alone (subagent_front.go)
	Front []SubagentFront `json:"front,omitempty"`
	Shape string          `json:"shape,omitempty"`
	// File is a file of the user's own it is kept in on this computer,
	// "" for the library's; FileHash what the file said when magpie last
	// wrote or took it in (subagent_file.go)
	File     string `json:"file,omitempty"`
	FileHash string `json:"fileHash,omitempty"`
}

// SubagentFile is a file magpie wrote for a subagent, and the hash of what
// it wrote there.
type SubagentFile struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// subagentNameRe is a name every agent takes: Cursor's and CodeBuddy's
// are lowercase letters, digits and -, Qwen Code's 2 to 50 characters
// that neither start nor end with - (validateName in its subagents).
var subagentNameRe = lazyre.New(`^[a-z0-9][a-z0-9-]{0,48}[a-z0-9]$`)

// reservedSubagents are names Qwen Code keeps for itself.
var reservedSubagents = []string{"self", "system", "user", "model", "tool", "config", "default", "main"}

const (
	maxSubagentDescription = 1000
	maxSubagentPrompt      = 100_000
	maxSubagentModel       = 200
)

// SubagentEfforts are the efforts a subagent may be set to run at, each
// one Claude Code's agent frontmatter and Codex's ReasoningEffort take.
var SubagentEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// SubagentAgents are the agents a subagent can be given, in the order the
// page lists them.
var SubagentAgents = []string{"claude", "codex", "opencode", "gemini", "qwen", "droid", "grok", "cursor", "copilot", "zcode"}

// subagentSpec is where an agent keeps its subagents and how it reads one.
type subagentSpec struct {
	dir string
	ext string
	// skills and mcp: the agent's file names the subagent's own; one
	// without uses all the agent has. model: it names the subagent's
	// model; one without runs it on the model the agent picks. effort:
	// it names the effort the subagent runs at
	skills, mcp, model, effort bool
	// tools: it names the tools the subagent may and may not use
	tools  bool
	render func(s *Subagent, skills, mcp []string) []byte
}

func (sp *subagentSpec) path(name string) string { return filepath.Join(sp.dir, name+sp.ext) }

// subagentSpecOf is where t's agent keeps its subagents and how it reads
// one; nil, and why, for one magpie can't give any. An agent in a WSL
// distro keeps them at its defaults under the distro's home, as
// wslTargetOf's files (the distro's variables that move them aren't
// read), opened through \\wsl.localhost; one in a folder the distro
// couldn't resolve a link of is given none, and says why.
func subagentSpecOf(t *Target) (*subagentSpec, string) {
	a := t.Agent
	kind, _, _ := strings.Cut(a.ID, "@")
	h, claude, codex, copilot := home(), claudeDir(), codexDir(), appdir.Getenv("COPILOT_HOME")
	var unreached error
	at := func(elem ...string) string { return filepath.Join(elem...) }
	if a.WSL != "" {
		if err := a.Unreached(); err != nil {
			return nil, err.Error()
		}
		h, copilot = a.Home, ""
		claude, codex = filepath.Join(h, ".claude"), filepath.Join(h, ".codex")
		at = func(elem ...string) string {
			o, err := agent.WSLOpen(a, filepath.Join(elem...))
			if err != nil && unreached == nil {
				unreached = err
			}
			return o
		}
	}
	if copilot == "" {
		copilot = filepath.Join(h, ".copilot")
	}
	md := func(dir string, keys func(s *Subagent, skills, mcp []string) [][2]string) *subagentSpec {
		return &subagentSpec{dir: dir, ext: ".md", render: func(s *Subagent, skills, mcp []string) []byte {
			return frontmatter(keys(s, skills, mcp), s.Prompt)
		}}
	}
	plain := func(s *Subagent, _, _ []string) [][2]string {
		return [][2]string{{"name", yamlStr(s.Name)}, {"description", yamlStr(s.Description)}}
	}
	var sp *subagentSpec
	switch kind {
	case "claude":
		sp = md(at(claude, "agents"), func(s *Subagent, skills, mcp []string) [][2]string {
			kv := plain(s, nil, nil)
			if claudeModelOK(s.Model) {
				kv = append(kv, [2]string{"model", modelYAML(s.Model)})
			}
			if len(skills) > 0 {
				kv = append(kv, [2]string{"skills", yamlList(skills)})
			}
			if len(mcp) > 0 {
				kv = append(kv, [2]string{"mcpServers", yamlList(mcp)})
			}
			if s.Effort != "" {
				kv = append(kv, [2]string{"effort", s.Effort})
			}
			// a plugin subagent's tools (#6137), named as Claude Code
			// sees them here
			if len(s.tools) > 0 {
				kv = append(kv, [2]string{"tools", yamlList(s.tools)})
			}
			if len(s.deny) > 0 {
				kv = append(kv, [2]string{"disallowedTools", yamlList(s.deny)})
			}
			// the rest of a Claude Code file it was imported from
			return withFront(kv, s.frontFor("claude"))
		})
		sp.skills, sp.mcp, sp.model, sp.effort, sp.tools = true, true, true, true, true
	case "codex":
		sp = &subagentSpec{dir: at(codex, "agents"), ext: ".toml", render: codexRole, model: true, effort: true}
	case "opencode":
		// named by its file; mode subagent is for the main agent to call,
		// unless the OpenCode file it was imported from says another
		has := openCodeProviders(a, h)
		sp = md(at(filepath.Dir(a.Path), "agents"), func(s *Subagent, _, _ []string) [][2]string {
			front, mode := s.frontFor("opencode"), "subagent"
			for _, e := range front {
				if v, ok := e.value().(string); e.Key == "mode" && ok && slices.Contains(openCodeModes, v) {
					mode = v
				}
			}
			kv := [][2]string{{"description", yamlStr(s.Description)}, {"mode", mode}}
			if openCodeModelOK(s.Model, has) {
				kv = append(kv, [2]string{"model", modelYAML(s.Model)})
			}
			return withFront(kv, front)
		})
		sp.model = true
	case "gemini":
		sp = md(at(h, ".gemini", "agents"), plain)
	case "qwen":
		sp = md(at(a.Dir, "agents"), plain)
	case "droid":
		sp = md(at(a.Dir, "droids"), func(s *Subagent, _, mcp []string) [][2]string {
			kv := plain(s, nil, nil)
			if len(mcp) > 0 {
				kv = append(kv, [2]string{"mcpServers", yamlList(mcp)})
			}
			return kv
		})
		sp.mcp = true
	case "grok":
		sp = md(at(a.Dir, "agents"), plain)
	case "cursor":
		sp = md(at(h, ".cursor", "agents"), plain)
	case "copilot":
		sp = md(at(copilot, "agents"), plain)
		sp.ext = ".agent.md"
	case "zcode":
		// ZCode 4.1.2's resolveUserSubagentRoot: <storage root>/agents,
		// name and description from the front matter, the prompt below
		// (#7477, AkimioJR)
		root, err := zcodeStorage(appdir.ZCodeHome(h))
		if err != nil {
			return nil, err.Error()
		}
		sp = md(at(root, "agents"), plain)
	default:
		return nil, "magpie can't give " + a.Name + " subagents: it reads none from a folder of its own"
	}
	if unreached != nil {
		return nil, unreached.Error()
	}
	return sp, ""
}

// zcodeStorage is ZCode's storage root for a home folder (its host's
// resolveZCodeStorageRoot): storage.dir in <home>/.zcode/cli/config.json,
// "~/.zcode" when unset, a leading ~/ the home folder. ZCode reads a
// relative one from where it was started, which magpie can't know, and
// a file it can't read leaves the root unknown.
func zcodeStorage(home string) (string, error) {
	cfg := filepath.Join(home, ".zcode", "cli", "config.json")
	raw, err := os.ReadFile(cfg)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(bytes.TrimSpace(edit.TrimBOM(raw))) == 0 {
		return filepath.Join(home, ".zcode"), nil
	}
	var c map[string]any
	if err == nil {
		err = json.Unmarshal(edit.TrimBOM(raw), &c)
	}
	if err != nil {
		return "", fmt.Errorf("ZCode's %s can't be read, so where it keeps its subagents is unknown: %w", cfg, err)
	}
	// a storage that isn't an object, or a dir that isn't a string, ZCode
	// reads as unset
	st, _ := c["storage"].(map[string]any)
	dir, _ := st["dir"].(string)
	dir = strings.TrimSpace(dir)
	switch {
	case dir == "":
		return filepath.Join(home, ".zcode"), nil
	case strings.HasPrefix(dir, "~/"):
		return filepath.Join(home, dir[2:]), nil
	case filepath.IsAbs(dir):
		return dir, nil
	}
	return "", fmt.Errorf("ZCode's storage.dir (%s) is relative to the folder ZCode starts in, so magpie can't tell where its subagents are", dir)
}

// yamlStr is s as a YAML scalar: JSON's quoted string is one.
func yamlStr(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

func yamlList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = yamlStr(x)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

func frontmatter(kv [][2]string, body string) []byte {
	var b strings.Builder
	b.WriteString("---\n")
	for _, p := range kv {
		if p[0] == "" {
			b.WriteString(p[1] + "\n") // a key as a file wrote it
			continue
		}
		b.WriteString(p[0] + ": " + p[1] + "\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimRight(body, "\n") + "\n")
	return []byte(b.String())
}

// codexRole is an agent role file as Codex reads one from its agents
// folder (codex-rs/agent-roles): name, description and its prompt as
// developer_instructions, each required, and the model it runs on when
// one is set. The file is a config layer (RawAgentRoleFileToml flattens
// ConfigToml), and its model is put over the lead's pick
// (AgentRoleOverrides in core/src/agent/role.rs), as is its
// model_reasoning_effort. A subagent with no model or effort is written
// as it was before there was one, as is one whose model Codex can't run
// (codexModelOK).
func codexRole(s *Subagent, _, _ []string) []byte {
	model := s.Model
	if !codexModelOK(model) {
		model = ""
	}
	b, _ := toml.Marshal(struct {
		Name                  string `toml:"name"`
		Description           string `toml:"description"`
		Model                 string `toml:"model,omitempty"`
		Effort                string `toml:"model_reasoning_effort,omitempty"`
		DeveloperInstructions string `toml:"developer_instructions,multiline"`
	}{s.Name, s.Description, model, s.Effort, strings.TrimRight(s.Prompt, "\n") + "\n"})
	return b
}

func subagentHash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (s *Subagent) check() error {
	if !subagentNameRe.MatchString(s.Name) {
		return fmt.Errorf("subagent name %q: use 2 to 50 lowercase letters, digits and -, not starting or ending with -", s.Name)
	}
	if slices.Contains(reservedSubagents, s.Name) {
		return fmt.Errorf("%s is a name agents keep for themselves", s.Name)
	}
	if s.Description == "" {
		return errors.New("a subagent needs a description: it is how the main agent knows when to use it")
	}
	if utf8.RuneCountInString(s.Description) > maxSubagentDescription {
		return fmt.Errorf("a subagent's description is at most %d characters", maxSubagentDescription)
	}
	if strings.TrimSpace(s.Prompt) == "" {
		return errors.New("a subagent needs a prompt")
	}
	if len(s.Prompt) > maxSubagentPrompt {
		return fmt.Errorf("a subagent's prompt is at most %d bytes", maxSubagentPrompt)
	}
	if len(s.Model) > maxSubagentModel || strings.ContainsFunc(s.Model, unicode.IsSpace) {
		return fmt.Errorf("subagent model %q: a model's id, without spaces, of at most %d bytes", s.Model, maxSubagentModel)
	}
	if s.Effort != "" && !slices.Contains(SubagentEfforts, s.Effort) {
		return fmt.Errorf("subagent effort %q: one of %s", s.Effort, strings.Join(SubagentEfforts, ", "))
	}
	for _, a := range s.Agents {
		if base, _, _ := strings.Cut(a, "@wsl:"); !slices.Contains(SubagentAgents, base) {
			return fmt.Errorf("%s can't be given subagents", a)
		}
	}
	// front matter is written in one agent's words, Claude Code's or
	// OpenCode's
	if len(s.Front) > 0 && s.Shape != "claude" && s.Shape != "opencode" {
		return fmt.Errorf("front matter is for Claude Code or OpenCode, not %q", s.Shape)
	}
	return nil
}

func (l *Library) subagent(name string) *Subagent {
	for _, s := range l.Subagents {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// renderSubagent is s as an agent's file: of its skills and servers,
// those the library still has, a server turned off (ServerOn) left out.
func (l *Library) renderSubagent(sp *subagentSpec, s *Subagent) []byte {
	var skills, mcp []string
	if sp.skills {
		for _, n := range s.Skills {
			if l.skill(n) != nil {
				skills = append(skills, n)
			}
		}
	}
	if sp.mcp {
		for _, n := range s.MCP {
			if x := l.server(n); x != nil && !x.Hidden {
				mcp = append(mcp, n)
			}
		}
	}
	if sp.tools && len(s.Tools)+len(s.Disallowed) > 0 {
		x := *s
		x.tools, x.deny = l.subagentToolNames(s.Tools), l.subagentToolNames(s.Disallowed)
		s = &x
	}
	return sp.render(s, skills, mcp)
}

func (l *Library) syncSubagents(t *Target, b *backups, res *Result) {
	id := t.Agent.ID
	a := l.applied(id)
	var want []*Subagent
	for _, s := range l.Subagents {
		if slices.Contains(s.Agents, id) {
			want = append(want, s)
		}
	}
	if len(a.Subagents) == 0 && len(want) == 0 || res.unreached(t) {
		return
	}
	sp, why := subagentSpecOf(t)
	if sp == nil {
		for _, s := range want {
			res.unfit(id, "subagent:"+s.Name, errors.New(why))
		}
		return
	}
	files := make([]ownFile, len(want))
	for i, s := range want {
		files[i] = ownFile{name: s.Name, path: sp.path(s.Name), body: func() []byte { return l.renderSubagent(sp, s) }}
	}
	a.Subagents = syncOwnFiles(t, "subagent", a.Subagents, files, b, res)
}

// ownFile is a file of its own magpie wants an agent to have, for the
// library's item called name: at path, with what body renders.
type ownFile struct {
	name, path string
	body       func() []byte
	// same is whether a file there says what body does in all but its line
	// ends and the like, for one magpie has no record of; nil: only the
	// very same bytes do
	same func(cur []byte) bool
	// takes is how the file's text is put into the library by hand, said
	// of one left as it is; "": there is no way
	takes string
	// clash is why an agent's change to the file isn't in the library,
	// and what there is to do about it; "" for none
	clash string
}

// syncOwnFiles writes each file wanted, and takes out every one magpie
// wrote before (had) that is wanted no more, for subagents and slash
// commands alike. A file still as magpie wrote it (its hash) is magpie's
// to rewrite or remove; one the user changed is theirs from then on; one
// by that name magpie didn't write is never touched, and is a problem
// under noun:name, unless it says what magpie would write, when it is
// taken as magpie's. It returns what magpie wrote, sorted by path. A
// sub-rule's file changed since stays among them as it was written: what
// was changed in it goes into the library, by a later sync when this one
// couldn't (takeInstrEdits), and one written moments ago is no problem yet.
func syncOwnFiles(t *Target, noun string, had []SubagentFile, want []ownFile, b *backups, res *Result) []SubagentFile {
	id := t.Agent.ID
	wanted := map[string]*ownFile{} // path → the file wanted there
	for i := range want {
		wanted[want[i].path] = &want[i]
	}
	done := map[string]bool{}
	changed := map[string]SubagentFile{} // path → a sub-rule's record
	var kept []SubagentFile
	write := func(name, path string, body []byte) bool {
		if err := b.keep(id, path); err != nil {
			res.fail(id, noun+":"+name, err)
			return false
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			res.fail(id, noun+":"+name, err)
			return false
		}
		if err := edit.WriteAtomic(path, body); err != nil {
			res.fail(id, noun+":"+name, err)
			return false
		}
		res.changed(id)
		return true
	}
	for _, f := range had {
		cur, err := os.ReadFile(f.Path)
		switch {
		case os.IsNotExist(err):
			// gone: written again below if it is still wanted
			continue
		case err != nil:
			// can't tell whether it is still magpie's: left, and kept on
			// record, untouched
			res.fail(id, noun+":"+f.Name, err)
			kept = append(kept, f)
			done[f.Path] = true
			continue
		case subagentHash(cur) != f.Hash:
			// changed since magpie wrote it: the user's from now on, which
			// the loop below says if the library still wants that name
			if w := wanted[f.Path]; noun == "subrule" && w != nil && w.name == f.Name {
				changed[f.Path] = f
			}
			continue
		}
		w := wanted[f.Path]
		if w == nil {
			if err := b.keep(id, f.Path); err != nil {
				res.fail(id, noun+":"+f.Name, err)
				kept = append(kept, f)
				continue
			}
			if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
				res.fail(id, noun+":"+f.Name, err)
				kept = append(kept, f)
				continue
			}
			if ns, _, ok := strings.Cut(f.Name, ":"); ok && noun == "command" && filepath.Base(filepath.Dir(f.Path)) == ns {
				// a plugin's folder of commands, once empty (a folder
				// with something in it isn't removed)
				os.Remove(filepath.Dir(f.Path))
			}
			res.changed(id)
			continue
		}
		done[f.Path] = true
		body := w.body()
		if !bytes.Equal(cur, body) && !write(w.name, f.Path, body) {
			kept = append(kept, f)
			continue
		}
		kept = append(kept, SubagentFile{Name: w.name, Path: f.Path, Hash: subagentHash(body)})
	}
	leave := func(path string) {
		if f, ok := changed[path]; ok {
			kept = append(kept, f)
		}
	}
	for _, w := range want {
		if done[w.path] {
			continue
		}
		body := w.body()
		cur, err := os.ReadFile(w.path)
		switch {
		case err == nil && bytes.Equal(cur, body):
			// the same as magpie would write: taken as magpie's
		case err == nil && w.same != nil && w.same(cur):
			// the same text: magpie's as well, and written as magpie does
			if !write(w.name, w.path, body) {
				leave(w.path)
				continue
			}
		case err == nil && noun == "subrule" && !settled(w.path):
			// an agent may still be writing it
			log.Printf("library: %s's sub-rule %s was written moments ago; it is left for the next sync", id, w.name)
			leave(w.path)
			continue
		case err == nil && w.clash != "":
			res.fail(id, noun+":"+w.name, fmt.Errorf("%s's %s at %s %s", t.Agent.Name, ownNoun[noun], w.path, w.clash))
			leave(w.path)
			continue
		case err == nil:
			takes := ""
			if w.takes != "" {
				takes = "; " + w.takes
			}
			res.fail(id, noun+":"+w.name, fmt.Errorf("%s has a %s of its own at %s, which magpie leaves as it is%s", t.Agent.Name, ownNoun[noun], w.path, takes))
			leave(w.path)
			continue
		case !os.IsNotExist(err):
			res.fail(id, noun+":"+w.name, err)
			leave(w.path)
			continue
		default:
			if !write(w.name, w.path, body) {
				continue
			}
		}
		kept = append(kept, SubagentFile{Name: w.name, Path: w.path, Hash: subagentHash(body)})
	}
	slices.SortFunc(kept, func(x, y SubagentFile) int { return strings.Compare(x.Path, y.Path) })
	return kept
}

// ownNoun is how a problem names what is in the agent's way.
var ownNoun = map[string]string{"subagent": "subagent", "command": "slash command", "rule": "rule", "subrule": "sub-rule"}

// ---- changes ---------------------------------------------------------------

// SaveSubagent adds a subagent, or replaces the one called old (renaming
// it: the files magpie wrote by the old name go).
func SaveSubagent(old string, s Subagent) (*Result, error) {
	s.Name = strings.TrimSpace(s.Name)
	s.Description = strings.Join(strings.Fields(s.Description), " ")
	s.Prompt = strings.TrimRight(strings.ReplaceAll(s.Prompt, "\r\n", "\n"), " \n\t")
	s.Model = strings.TrimSpace(s.Model)
	s.Effort = strings.ToLower(strings.TrimSpace(s.Effort))
	// front matter cleared on the page: none, for no agent; a model it
	// names is the subagent's
	if s.Front != nil {
		s.TakeFrontModel()
		if len(s.Front) == 0 {
			s.Shape = ""
		}
	}
	if err := s.check(); err != nil {
		return nil, err
	}
	return change(func(l *Library) error {
		if s.Name != old && l.subagent(s.Name) != nil {
			return fmt.Errorf("the library already has a subagent called %s", s.Name)
		}
		file, err := l.ownSubagentPath(s.Name, s.File)
		if err != nil {
			return err
		}
		s.From, s.FromHash, s.File, s.FileHash = nil, "", file, ""
		if old != "" {
			i := slices.IndexFunc(l.Subagents, func(x *Subagent) bool { return x.Name == old })
			if i < 0 {
				return fmt.Errorf("no subagent called %s", old)
			}
			was := l.Subagents[i]
			// where it was imported from stays, its edits telling an
			// import again to leave it alone
			s.From, s.FromHash = was.From.clone(), was.FromHash
			// a plugin subagent's tools, which the page doesn't edit
			if s.Tools == nil && s.Disallowed == nil {
				s.Tools, s.Disallowed = slices.Clone(was.Tools), slices.Clone(was.Disallowed)
			}
			// nor the front matter of the file it was imported from
			if s.Front == nil {
				s.Front, s.Shape = slices.Clone(was.Front), was.Shape
			}
			if was.file() == s.file() {
				s.FileHash = was.FileHash
			} else {
				dropSubagentFile(was)
			}
			l.Subagents = slices.Delete(l.Subagents, i, i+1)
			if old != s.Name {
				l.renameProjectSubagents(old, s.Name)
			}
		}
		// a file of the user's own that is there already is what it says
		if file != "" && s.FileHash == "" {
			if b, err := os.ReadFile(file); err == nil {
				x, err := readOwnSubagent(s.Name, b)
				if err != nil {
					return fmt.Errorf("%s: %v", file, err)
				}
				s.Description, s.Prompt, s.Model, s.Effort, s.Skills, s.MCP = x.Description, x.Prompt, x.Model, x.Effort, x.Skills, x.MCP
				s.FileHash = subagentHash(b)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		s.Skills = slices.Compact(slices.Sorted(slices.Values(s.Skills)))
		s.MCP = slices.Compact(slices.Sorted(slices.Values(s.MCP)))
		s.Agents = orNone(slices.Compact(slices.Sorted(slices.Values(s.Agents))))
		l.Subagents = append(l.Subagents, &s)
		return nil
	})
}

// SubagentAgentsSet sets which agents get a subagent.
func SubagentAgentsSet(name string, agents []string) (*Result, error) {
	return change(func(l *Library) error {
		s := l.subagent(name)
		if s == nil {
			return fmt.Errorf("no subagent called %s", name)
		}
		c := *s
		c.Agents = agents
		if err := c.check(); err != nil {
			return err
		}
		s.Agents = orNone(slices.Compact(slices.Sorted(slices.Values(agents))))
		return nil
	})
}

// EverySubagentAgents gives every subagent of the library to the agents,
// or takes every one from them, the others keeping theirs (chenxiang on
// Discord: one agent's at once, not row by row), as EverySkillAgents.
func EverySubagentAgents(agents []string, on bool) (*Result, error) {
	if len(agents) == 0 {
		return nil, errors.New("no agents to give the subagents to")
	}
	for _, a := range agents {
		if base, _, _ := strings.Cut(a, "@wsl:"); !slices.Contains(SubagentAgents, base) {
			return nil, fmt.Errorf("%s can't be given subagents", a)
		}
	}
	return change(func(l *Library) error {
		for _, s := range l.Subagents {
			kept := slices.DeleteFunc(slices.Clone(s.Agents), func(a string) bool { return slices.Contains(agents, a) })
			if on {
				kept = append(kept, agents...)
			}
			c := *s
			c.Agents = kept
			if err := c.check(); err != nil {
				return err
			}
			s.Agents = orNone(slices.Compact(slices.Sorted(slices.Values(kept))))
		}
		return nil
	})
}

// namesSubagents says whether the library gives the agent id a subagent,
// or holds a file of one it wrote there.
func (l *Library) namesSubagents(id string) bool {
	if a := l.Applied[id]; a != nil && len(a.Subagents) > 0 {
		return true
	}
	return slices.ContainsFunc(l.Subagents, func(s *Subagent) bool { return slices.Contains(s.Agents, id) })
}

// RemoveSubagents takes the subagents named out of the library, and the
// files magpie wrote of them, still as it wrote them, out of every agent.
func RemoveSubagents(names []string) (*Result, error) {
	if len(names) == 0 {
		return nil, errors.New("no subagents to remove")
	}
	return change(func(l *Library) error {
		for _, n := range names {
			if l.subagent(n) == nil {
				return fmt.Errorf("no subagent called %s", n)
			}
		}
		l.Subagents = slices.DeleteFunc(l.Subagents, func(s *Subagent) bool {
			if slices.Contains(names, s.Name) {
				dropSubagentFile(s)
				return true
			}
			return false
		})
		return nil
	})
}

// ---- the page --------------------------------------------------------------

// SubagentView is a library subagent, and where each agent has it.
type SubagentView struct {
	*Subagent
	// Files are, for each agent it was written to, the file
	Files map[string]string `json:"files,omitempty"`
	// Path is the file it is kept in on this computer, to edit it in;
	// FileError why an edit there wasn't taken in
	Path      string `json:"path,omitempty"`
	FileError string `json:"fileError,omitempty"`
	// Problems are the agents it couldn't be given to, and why
	Problems map[string]string `json:"problems,omitempty"`
	// FrontLeft are the keys of its front matter no agent's file is
	// given (frontLeft), for the page to name
	FrontLeft []string `json:"frontLeft,omitempty"`
}

// SubagentAgentView is an agent the Subagents tab lists.
type SubagentAgentView struct {
	ID string `json:"id"`
	// Dir is where its subagents are; No is why magpie can't give it any
	Dir string `json:"dir,omitempty"`
	No  string `json:"no,omitempty"`
	WSL bool   `json:"wsl,omitempty"`
	// Asleep is its WSL distro, stopped now: what is ticked for it is
	// written there the next time the distro runs
	Asleep string `json:"asleep,omitempty"`
	// Elsewhere are the other computers it is on, not being on this one
	// (elsewhere.go)
	Elsewhere []string `json:"elsewhere,omitempty"`
	// Skills and MCP: its subagents take skills, servers of their own;
	// one that doesn't uses all the agent has
	Skills bool `json:"skills,omitempty"`
	MCP    bool `json:"mcp,omitempty"`
	// Model: its subagents run on a model of their own when one is set;
	// one that doesn't runs them on the model the agent picks
	Model bool `json:"model,omitempty"`
	// Effort: its subagents run at an effort of their own when one is
	// set; one that doesn't runs them at the agent's
	Effort bool `json:"effort,omitempty"`
}

// subagentsView is the Subagents page for these agents, and those in
// stopped WSL distros (asleep) that the page lists by what magpie last
// knew of them (asleepView): at the folder it last saw, with nothing of
// theirs opened (#3896); a tick for one is written there the next time
// its distro runs (Woken).
func (l *Library) subagentsView(targets []*Target, asleep []*agent.Agent, of func(string) map[string]string) ([]SubagentView, []SubagentAgentView) {
	agents := []SubagentAgentView{}
	for _, t := range targets {
		if base, _, _ := strings.Cut(t.Agent.ID, "@wsl:"); !slices.Contains(SubagentAgents, base) {
			continue
		}
		sp, why := subagentSpecOf(t)
		av := SubagentAgentView{ID: t.Agent.ID, No: why, WSL: t.Agent.WSL != ""}
		if sp != nil {
			av.Dir, av.Skills, av.MCP, av.Model, av.Effort = sp.dir, sp.skills, sp.mcp, sp.model, sp.effort
		}
		agents = append(agents, av)
	}
	for _, a := range asleep {
		kind, _, _ := strings.Cut(a.ID, "@")
		if !slices.Contains(SubagentAgents, kind) {
			continue
		}
		sh := shapeOf(a)
		if sh == nil && !l.namesSubagents(a.ID) {
			continue
		}
		// what its subagents take is its kind's; where they are, what the
		// distro had when it last ran
		sp, _ := subagentSpecOf(&Target{Agent: &agent.Agent{ID: kind}})
		av := SubagentAgentView{ID: a.ID, WSL: true, Asleep: a.WSL}
		if sh != nil {
			av.Dir = sh.Subagents
		}
		if sp != nil {
			av.Skills, av.MCP, av.Model, av.Effort = sp.skills, sp.mcp, sp.model, sp.effort
		}
		agents = append(agents, av)
	}
	// an agent on another computer syncing this library (elsewhere.go)
	agents = append(agents, elsewhereSubagents(onHere(targets, asleep))...)
	views := []SubagentView{}
	for _, s := range l.Subagents {
		c := *s
		c.Agents = orNone(c.Agents)
		sv := SubagentView{Subagent: &c, Problems: of("subagent:" + s.Name), Path: s.file(), FileError: subagentFileError(s), FrontLeft: s.frontLeft()}
		c.FileHash = ""
		for id, a := range l.Applied {
			for _, f := range a.Subagents {
				if f.Name == s.Name && slices.Contains(s.Agents, id) {
					if sv.Files == nil {
						sv.Files = map[string]string{}
					}
					sv.Files[id] = f.Path
				}
			}
		}
		for _, av := range agents {
			if av.No != "" && slices.Contains(s.Agents, av.ID) {
				if sv.Problems == nil {
					sv.Problems = map[string]string{}
				}
				if sv.Problems[av.ID] == "" {
					sv.Problems[av.ID] = av.No
				}
			}
		}
		views = append(views, sv)
	}
	return views, agents
}
