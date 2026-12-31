package library

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/tidwall/gjson"
)

// OwnResource is something the project's own files already give an agent,
// that magpie didn't place (#7245, #7247): shown read-only, never changed
// or taken away. Credentials never go in it: a server's URL, arguments and
// environment stay in the project's file, only its transport is read.
type OwnResource struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Agent       string `json:"agent,omitempty"`
	Event       string `json:"event,omitempty"`
	Description string `json:"description,omitempty"`
	Transport   string `json:"transport,omitempty"`
	// Library is, for a skill, what the library has by its folder's name:
	// "same" a skill with the very same files, "other" another, "" none.
	// Take over offers the library's own for the first and refuses the
	// second (ProjectSkillTakeOver)
	Library string `json:"library,omitempty"`
}

// ownResources reads, by kind (skills, servers, hooks, subagents), what the
// project's folder has that magpie didn't write. A file it can't read or a
// link out of the folder is left out: unknown, never a wrong list.
func (p *Project) ownResources() map[string][]OwnResource {
	guard := p.guard()
	out := map[string][]OwnResource{"skills": p.ownSkillsAll(guard)}
	ids := make([]string, 0, len(projectMCPFiles))
	for id := range projectMCPFiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	seen := map[string]bool{}
	for _, id := range ids {
		rel, format := p.mcpRel(id)
		if seen[rel] {
			continue
		}
		seen[rel] = true
		out["servers"] = append(out["servers"], p.ownServers(guard, id, rel, format)...)
	}
	for _, id := range []string{"agy", "claude", "codex"} {
		out["hooks"] = append(out["hooks"], p.ownHooks(guard, id)...)
	}
	ids = ids[:0]
	for id := range projectSubagentDirs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out["subagents"] = append(out["subagents"], p.ownSubagents(guard, id)...)
	}
	out["pi"] = p.ownPi(guard)
	for k, rows := range out {
		if len(rows) == 0 {
			delete(out, k)
		}
	}
	return out
}

// ownSkillsAll are the skills of the project's own in every folder an
// agent reads a project's skills from.
func (p *Project) ownSkillsAll(guard *folderGuard) []OwnResource {
	var dirs []string
	for _, rel := range projectSkillsDirs {
		if !slices.Contains(dirs, rel) {
			dirs = append(dirs, rel)
		}
	}
	sort.Strings(dirs)
	var out []OwnResource
	for _, rel := range dirs {
		out = append(out, p.ownSkillsWith(guard, rel)...)
	}
	return out
}

func (p *Project) ownSkills(rel string) []OwnResource {
	return p.ownSkillsWith(p.guard(), rel)
}

func (p *Project) ownSkillsWith(guard *folderGuard, rel string) []OwnResource {
	dir := filepath.Join(p.Dir, filepath.FromSlash(rel))
	if !exists(dir) || guard.inside(dir) != nil {
		return nil
	}
	var out []OwnResource
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		path := rel + "/" + e.Name()
		abs := filepath.Join(dir, e.Name())
		if slices.Contains(p.Placed, path) || ours(abs, e.Name()) || guard.insideUncached(abs) != nil ||
			guard.insideUncached(filepath.Join(abs, "SKILL.md")) != nil {
			continue
		}
		if m, ok := readMeta(abs); ok {
			name := e.Name()
			if m.Name != "" {
				name = m.Name
			}
			out = append(out, OwnResource{Name: name, Path: path, Description: m.Description})
		}
	}
	return out
}

func (p *Project) ownServers(guard *folderGuard, id, rel string, format mcpFormat) []OwnResource {
	abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
	if !exists(abs) || guard.insideUncached(abs) != nil {
		return nil
	}
	f := &mcpFile{Path: abs, Format: format}
	entries, err := f.entries()
	if err != nil {
		return nil
	}
	var out []OwnResource
	for name, entry := range entries {
		if slices.Contains(p.Wrote[rel], name) || id == "codex" && slices.Contains(p.CodexOff, name) {
			continue
		}
		row := OwnResource{Name: name, Path: rel, Agent: id}
		if s, ok := f.decode(name, entry); ok {
			row.Transport = s.Transport
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (p *Project) ownHooks(guard *folderGuard, id string) []OwnResource {
	rels := []string{projectHookFiles[id]}
	if id == "claude" {
		rels = []string{".claude/settings.json", projectHookFiles[id]}
	}
	var out []OwnResource
	for _, rel := range rels {
		abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
		if !exists(abs) || guard.insideUncached(abs) != nil {
			continue
		}
		doc, err := readHooksFile(abs)
		if err != nil {
			continue
		}
		if id == "agy" {
			out = append(out, p.ownAgyHooks(doc, rel)...)
			continue
		}
		events := gjson.GetBytes(doc, "hooks").Map()
		names := make([]string, 0, len(events))
		for ev := range events {
			names = append(names, ev)
		}
		sort.Strings(names)
		for _, ev := range names {
			list, err := hookList(doc, abs, ev)
			if err != nil {
				continue
			}
			for _, raw := range list {
				if p.wroteHook(id, ev, raw) {
					continue
				}
				for _, c := range ownHookCommands(raw) {
					out = append(out, OwnResource{Name: c, Path: rel, Agent: id, Event: ev})
				}
			}
		}
	}
	return out
}

// ownAgyHooks are the commands an Antigravity hooks.json runs that magpie
// didn't write: every named hook's, and those in magpie's own ("magpie")
// it has no record of.
func (p *Project) ownAgyHooks(doc []byte, rel string) []OwnResource {
	var out []OwnResource
	top := gjson.ParseBytes(doc).Map()
	for _, name := range slices.Sorted(maps.Keys(top)) {
		v := top[name]
		if !v.IsObject() {
			continue
		}
		events := v.Map()
		for _, ev := range slices.Sorted(maps.Keys(events)) {
			if ev == "enabled" || !events[ev].IsArray() {
				continue
			}
			for _, e := range events[ev].Array() {
				raw := json.RawMessage(e.Raw)
				if name == "magpie" && p.wroteHook("agy", ev, raw) {
					continue
				}
				for _, c := range ownHookCommands(raw) {
					out = append(out, OwnResource{Name: c, Path: rel, Agent: "agy", Event: ev})
				}
			}
		}
	}
	return out
}

// wroteHook is whether raw is an entry magpie wrote, byte for byte.
func (p *Project) wroteHook(id, ev string, raw json.RawMessage) bool {
	return slices.ContainsFunc(p.HookRecs[id], func(r HookEntry) bool {
		return r.Event == ev && sameEntry(r.Entry, raw)
	})
}

func sameEntry(a, b json.RawMessage) bool {
	var x, y bytes.Buffer
	if json.Compact(&x, a) != nil || json.Compact(&y, b) != nil {
		return false
	}
	return bytes.Equal(x.Bytes(), y.Bytes())
}

// ownHookCommands are the commands an entry runs: its own, or those of the
// group it holds (Claude Code's { matcher, hooks: [...] }).
func ownHookCommands(raw json.RawMessage) []string {
	var e map[string]any
	if json.Unmarshal(raw, &e) != nil {
		return nil
	}
	var out []string
	hooks, _ := e["hooks"].([]any)
	for _, h := range append([]any{e}, hooks...) {
		hm, _ := h.(map[string]any)
		if cmd := hookText(hm); cmd != "" {
			out = append(out, cmd)
		}
	}
	return out
}

func (p *Project) ownSubagents(guard *folderGuard, id string) []OwnResource {
	sp := projectSubagentSpec(p, id)
	if sp == nil || !exists(sp.dir) || guard.inside(sp.dir) != nil {
		return nil
	}
	var out []OwnResource
	entries, _ := os.ReadDir(sp.dir)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), sp.ext) {
			continue
		}
		abs := filepath.Join(sp.dir, e.Name())
		if guard.insideUncached(abs) != nil {
			continue
		}
		rel := p.rel(abs)
		body, err := os.ReadFile(abs)
		if err != nil || slices.ContainsFunc(p.AgentFiles, func(f SubagentFile) bool {
			return f.Path == rel && f.Hash == subagentHash(body)
		}) {
			continue
		}
		m := parseMeta(body)
		name := m.Name
		if name == "" {
			name = strings.TrimSuffix(e.Name(), sp.ext)
		}
		out = append(out, OwnResource{Name: name, Path: rel, Agent: id, Description: m.Description})
	}
	return out
}

// ownPi are the packages the project's .pi/settings.json declares that magpie
// didn't write: its own, which can be adopted (#7249).
func (p *Project) ownPi(guard *folderGuard) []OwnResource {
	abs := filepath.Join(p.Dir, filepath.FromSlash(piSettingsRel))
	if !exists(abs) || guard.insideUncached(abs) != nil {
		return nil
	}
	list, err := projectPiList(abs)
	if err != nil {
		return nil
	}
	var out []OwnResource
	for _, r := range list {
		pk, ok := piPackageOf(r)
		if !ok || slices.ContainsFunc(p.PiRecs, func(x PiRec) bool { return piIDOf(x.Source) == piIDOf(pk.Source) }) {
			continue
		}
		row := OwnResource{Name: pk.Source, Path: piSettingsRel, Agent: "pi"}
		if !pk.On {
			row.Event = "off"
		}
		if pk.Filtered {
			row.Description = "filtered"
		}
		out = append(out, row)
	}
	return out
}

// ProjectSkillEverywhere gives a skill of the project's own (ownSkills) to
// the agents user-wide, which only the user does, on that one skill
// (jasonidae on X): magpie never raises one by itself, nor one several
// projects have. The library links the project's folder as it is, as an
// install from a folder does, so its files stay the project's and an edit
// made there is what every agent gets; the project keeps it as its own.
// It goes to the agents here that read the folder it is in, in a project.
func ProjectSkillEverywhere(ctx context.Context, dir, rel string) (*Result, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	p := l.project(dir)
	if p == nil {
		return nil, fmt.Errorf("no project %s", dir)
	}
	folder := pathpkg.Dir(rel)
	if !slices.Contains(slices.Collect(maps.Values(projectSkillsDirs)), folder) ||
		!slices.ContainsFunc(p.ownSkills(folder), func(o OwnResource) bool { return o.Path == rel }) {
		return nil, fmt.Errorf("%s has no skill of its own at %s", p.Dir, rel)
	}
	var agents []string
	for _, t := range Targets() {
		if !t.Gone && t.Skills != "" && ProjectSkillsDir(t.Agent.ID) == folder && !slices.Contains(agents, t.Agent.ID) {
			agents = append(agents, t.Agent.ID)
		}
	}
	if len(agents) == 0 {
		return nil, fmt.Errorf("no agent here reads a project's %s", folder)
	}
	abs := filepath.Join(p.Dir, filepath.FromSlash(rel))
	return InstallSkillsCtx(ctx, filepath.Dir(abs), []string{filepath.Base(abs)}, agents)
}
