package library

// One client, one entry. A plugin can add an agent for a client magpie
// already gives the Library to: magpie-agent-trae adds trae-local, whose
// agent.library names ~/.trae-cn/skills and TRAE CN's mcp.json, and TRAE
// CN was an entry of its own (apps). Every picker on the Library's pages
// listed both, MCP servers, Skills and Claude plugins alike, and the two
// wrote one folder and one file in their own ways: links and copies in
// ~/.trae-cn/skills, Claude's shape and TRAE CN's in its mcp.json (#10378,
// AXmake110 on X, xuanyi883-sudo).
//
// A plugin's agent that reads a built-in entry's very skills folder or MCP
// file (sameClient) is that client. The built-in entry is the one listed:
// its places are read from the client itself, and it gives each kind as
// the client takes it (TRAE CN takes copies, in its own shape). It
// covers the plugin's agent (Target.Covers): a kind the built-in has no
// place for comes from the plugin's (trae-local's user_rules for
// instructions), and what was ticked for the plugin's agent is the
// built-in's from the next sync (carryCovered). The plugin's agent is
// still the Agents page's, with its models and its bridge: only the
// Library lists it no more.

import (
	"errors"
	"os"
	"slices"
)

// onePlace is whether a and b are one file or folder, links followed,
// either of them there yet or not (samePlace).
func onePlace(a, b string) bool {
	return a != "" && b != "" && samePlace(realBelow(a), realBelow(b))
}

// sameClient is whether p, an agent a plugin adds, reads b's very skills
// folder or MCP file, whatever shape it writes there. ~/.agents/skills
// is no client's own: every agent reading it is one of its own.
func sameClient(b, p *Target) bool {
	if b.Agent.WSL != p.Agent.WSL {
		return false
	}
	if b.Skills != "" && p.Skills != "" && onePlace(b.Skills, p.Skills) && !onePlace(p.Skills, sharedSkillsDir()) {
		return true
	}
	return b.MCP != nil && p.MCP != nil && onePlace(b.MCP.Path, p.MCP.Path)
}

// oneClient is ts without the plugins' agents that are a built-in
// entry's client (sameClient), each covered by that entry instead,
// which takes its place for a kind it has none of its own for.
func oneClient(ts []*Target) []*Target {
	out := make([]*Target, 0, len(ts))
	for _, p := range ts {
		if p.Agent.Plugin == "" {
			out = append(out, p)
			continue
		}
		i := slices.IndexFunc(ts, func(b *Target) bool { return b.Agent.Plugin == "" && sameClient(b, p) })
		if i < 0 {
			out = append(out, p)
			continue
		}
		b := ts[i]
		b.Covers = append(b.Covers, p.Agent.ID)
		b.covered = append(b.covered, p)
		if b.Instructions == "" && p.Instructions != "" {
			b.Instructions, b.Field, b.Front = p.Instructions, p.Field, p.Front
		}
		if b.MCP == nil && p.MCP != nil {
			b.MCP = p.MCP
		}
		if b.Skills == "" && p.Skills != "" {
			b.Skills = p.Skills
		}
	}
	return out
}

// coveredBy is the target covering the agent by that id, nil when none
// does.
func coveredBy(id string) *Target {
	for _, t := range Targets() {
		if slices.Contains(t.Covers, id) {
			return t
		}
	}
	return nil
}

// carryCovered gives each target what was ticked for the agents it
// covers, in their place: the library's skills, servers, instructions
// and the rest, each project's, and what magpie wrote at a place they
// share, for a sync to keep and take out as its own. Once carried, the
// covered agent is named nowhere, so unticking the one entry takes it
// away for good.
func (l *Library) carryCovered(all []*Target) {
	for _, t := range all {
		for _, c := range t.covered {
			l.carryAgent(c, t)
		}
	}
}

func (l *Library) carryAgent(from, to *Target) {
	f, t := from.Agent.ID, to.Agent.ID
	swap := func(ids []string) []string {
		i := slices.Index(ids, f)
		if i < 0 {
			return ids
		}
		if slices.Contains(ids, t) {
			return slices.Delete(slices.Clone(ids), i, i+1)
		}
		out := slices.Clone(ids)
		out[i] = t
		slices.Sort(out)
		return out
	}
	swapAll := func(m map[string][]string) {
		for k, ids := range m {
			m[k] = swap(ids)
		}
	}
	for _, s := range l.Skills {
		s.Agents = swap(s.Agents)
	}
	for _, s := range l.MCP {
		s.Agents = swap(s.Agents)
	}
	for _, h := range l.Hooks {
		h.Agents = swap(h.Agents)
	}
	for _, e := range l.Env {
		e.Agents = swap(e.Agents)
	}
	for _, s := range l.Subagents {
		s.Agents = swap(s.Agents)
	}
	for _, c := range l.Commands {
		c.Agents = swap(c.Agents)
	}
	for _, r := range l.Rules {
		r.Agents = swap(r.Agents)
	}
	for _, p := range l.Plugins {
		p.Agents = swap(p.Agents)
	}
	l.Instructions.Agents = swap(l.Instructions.Agents)
	for i := range l.Instructions.Sets {
		l.Instructions.Sets[i].Agents = swap(l.Instructions.Sets[i].Agents)
	}
	var project func(p *Project)
	project = func(p *Project) {
		swapAll(p.Skills)
		swapAll(p.Servers)
		swapAll(p.Subagents)
		swapAll(p.Hooks)
		swapAll(p.Plugins)
		p.InstrAgents = swap(p.InstrAgents)
		for _, tr := range p.Trees {
			project(tr)
		}
	}
	for _, p := range l.Projects {
		project(p)
	}
	if h, ok := l.SkillHow[f]; ok {
		if _, own := l.SkillHow[t]; !own {
			l.SkillHow[t] = h
		}
		delete(l.SkillHow, f)
	}
	// the covered agent's own additions to the shared instructions, when
	// the one entry has none
	if x := extraPath(f); readText(x) != "" && readText(extraPath(t)) == "" {
		if err := os.Rename(x, extraPath(t)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return
		}
	}
	l.carryApplied(from, to)
}

// carryApplied records what magpie wrote for from at a place to has too
// as to's: to's sync then keeps it, reshapes it the way the client takes
// it, and takes it out when it is unticked. What was written at a place
// of from's alone stays recorded for from.
func (l *Library) carryApplied(from, to *Target) {
	a := l.Applied[from.Agent.ID]
	if a == nil {
		return
	}
	b := l.applied(to.Agent.ID)
	union := func(x, y []string) []string {
		for _, s := range y {
			if !slices.Contains(x, s) {
				x = append(x, s)
			}
		}
		slices.Sort(x)
		return x
	}
	if len(a.Skills) > 0 && onePlace(from.Skills, to.Skills) {
		b.Skills, a.Skills = union(b.Skills, a.Skills), nil
		b.Router, a.Router = b.Router || a.Router, false
		b.RouterUnnamed, a.RouterUnnamed = max(b.RouterUnnamed, a.RouterUnnamed), 0
	}
	if len(a.MCP) > 0 && from.MCP != nil && to.MCP != nil && onePlace(from.MCP.Path, to.MCP.Path) {
		b.MCP, a.MCP = union(b.MCP, a.MCP), nil
		for k, v := range a.ToolsOff {
			if _, ok := b.ToolsOff[k]; !ok {
				if b.ToolsOff == nil {
					b.ToolsOff = map[string][]string{}
				}
				b.ToolsOff[k] = v
			}
		}
		for k, v := range a.Startup {
			if _, ok := b.Startup[k]; !ok {
				if b.Startup == nil {
					b.Startup = map[string]float64{}
				}
				b.Startup[k] = v
			}
		}
		for k, v := range a.Calls {
			if _, ok := b.Calls[k]; !ok {
				if b.Calls == nil {
					b.Calls = map[string]float64{}
				}
				b.Calls[k] = v
			}
		}
		for k, v := range a.Direct {
			if _, ok := b.Direct[k]; !ok {
				if b.Direct == nil {
					b.Direct = map[string][]string{}
				}
				b.Direct[k] = v
			}
		}
		for k, v := range a.Own {
			if _, ok := b.Own[k]; !ok {
				if b.Own == nil {
					b.Own = map[string]map[string]any{}
				}
				b.Own[k] = v
			}
		}
		a.ToolsOff, a.Startup, a.Calls, a.Direct, a.Own = nil, nil, nil, nil, nil
	}
	if (a.Instructions || a.InstrHash != "") && onePlace(from.Instructions, to.Instructions) && !b.Instructions && b.InstrHash == "" {
		b.Instructions, b.InstrHash = a.Instructions, a.InstrHash
		a.Instructions, a.InstrHash = false, ""
	}
	if a.empty() {
		delete(l.Applied, from.Agent.ID)
	}
	if b.empty() {
		delete(l.Applied, to.Agent.ID)
	}
}
