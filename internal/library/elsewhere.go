package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// The agents on the other computers whose library is synced with this
// one's (立夏 on Discord: Codex and magpie on Windows, Hermes Agent and
// magpie on Linux, one library through a WebDAV sync, and nothing on
// Windows could be ticked for Hermes). Each computer puts the agents it
// has, with the places each keeps its instructions, MCP servers, skills
// and subagents (a shape, as a stopped WSL distro's agent is known by),
// beside the sync's file on the server, in a record of its own (davsync's
// agents.go): none is ever written over by another. The records of the
// others are kept here, in elsewhere.json, and the Library lists their
// agents with this computer's (AgentView.Elsewhere), to be ticked as any
// agent is. A tick is kept in library.json, which the sync already
// carries for an agent this computer hasn't; the computer the agent is on
// gives it what is ticked at its next sync. Nothing is written for such an
// agent here: it is no target. An agent found on this computer too is
// listed as this one's, its ticks being the same ticks. A computer with
// no sync, or that doesn't sync its library, keeps no record and lists
// none (SetElsewhere(nil)).

// Computer is one computer's record of its agents: its id and name as
// the Usage page knows them (usage.Computer), when it was made, the
// library's parts it leaves out of the sync (Parts), and its agents.
type Computer struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	At     time.Time   `json:"at"`
	Off    []string    `json:"off,omitempty"`
	Agents []HereAgent `json:"agents"`
}

// elsewhereFile is elsewhere.json: the parts this computer leaves out of
// the sync, and the others' records.
type elsewhereFile struct {
	Off       []string   `json:"off,omitempty"`
	Computers []Computer `json:"computers"`
}

// HereAgent is one agent in a computer's record, with its shape.
type HereAgent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon,omitempty"`
	Shape *shape `json:"shape"`
}

// elsewhereFor is how long a record not made again is listed: a computer
// puts its record up again within a week (davsync), so one older than
// this is a computer that stopped syncing, or was set up afresh under a
// new id.
const elsewhereFor = 30 * 24 * time.Hour

// maxElsewhere bounds what one record can list.
const maxElsewhere = 200

func elsewherePath() string { return filepath.Join(settings.Dir(), "elsewhere.json") }

// shapeFrom is t's shape: where it keeps each kind of item, and what its
// MCP file can take.
func shapeFrom(t *Target) shape {
	sh := shape{Instructions: t.Instructions, Skills: t.Skills, SkillsAlso: t.SkillsAlso, MCPVia: t.MCPVia}
	if t.MCP != nil {
		sh.MCP = t.MCP.Path
		sh.NoSSE = t.MCP.supports(&Server{Transport: "sse"}) != nil
		sh.NoRemote = t.MCP.supports(&Server{Transport: "http"}) != nil
		sh.CommandsOnly = t.MCP.Format == fmtScience
		sh.NoEnvRefs = t.MCP.refsOf() == envSyntax{}
		sh.ToolsOff = toolsOffOf(t) != toolsNone
		sh.Startup = t.MCP.Format == fmtCodex
	}
	if sp, _ := subagentSpecOf(t); sp != nil {
		sh.Subagents = sp.dir
	}
	return sh
}

// Mine is this computer's agents for its record: those the library gives
// things to here, and a stopped WSL distro's by what magpie last knew of
// them. One that keeps none of the four anywhere is left out.
func Mine() []HereAgent {
	ts, asleep := targetsAsleep(false)
	out := []HereAgent{}
	seen := map[string]bool{}
	add := func(a *agent.Agent, sh shape) {
		if seen[a.ID] || sh.Instructions == "" && sh.MCP == "" && sh.Skills == "" && sh.Subagents == "" {
			return
		}
		seen[a.ID] = true
		// a Windows program path runs on Windows, not in its WSL distros
		sh.Windows = runtime.GOOS == "windows" && a.WSL == ""
		out = append(out, HereAgent{ID: a.ID, Name: a.Name, Icon: a.Icon, Shape: &sh})
	}
	for _, t := range ts {
		add(t.Agent, shapeFrom(t))
	}
	for _, a := range asleep {
		if sh := shapeOf(a); sh != nil {
			add(a, *sh)
		}
	}
	slices.SortFunc(out, func(a, b HereAgent) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// SetElsewhere keeps the other computers' records, as the sync brought
// them, and off, the library's parts this computer leaves out of the sync
// (GenevaVelm7852's Skills and MCP servers switches): a part either
// computer leaves out is never given across, so an agent on another
// computer is offered only the parts both sync. None takes them all away
// (sync off, or the library not synced).
func SetElsewhere(off []string, cs []Computer) error {
	if len(cs) == 0 {
		if err := os.Remove(elsewherePath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	slices.SortFunc(cs, func(a, b Computer) int { return strings.Compare(a.ID, b.ID) })
	b, err := json.MarshalIndent(elsewhereFile{Off: off, Computers: cs}, "", "  ")
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(elsewherePath()); err == nil && string(old) == string(b)+"\n" {
		return nil
	}
	return edit.WriteAtomic(elsewherePath(), append(b, '\n'))
}

// ElsewhereKept is the other computers' records as kept; none when they
// can't be read.
func ElsewhereKept() []Computer { return elsewhereRead().Computers }

func elsewhereRead() elsewhereFile {
	var f elsewhereFile
	b, err := os.ReadFile(elsewherePath())
	if err != nil || json.Unmarshal(b, &f) != nil {
		return elsewhereFile{}
	}
	return f
}

// elsewhere is the other computers' records still listed, newest first,
// each agent's shape without the parts either computer leaves out.
func elsewhere() []Computer {
	f := elsewhereRead()
	cs := slices.DeleteFunc(f.Computers, func(c Computer) bool { return time.Since(c.At) > elsewhereFor })
	slices.SortStableFunc(cs, func(a, b Computer) int { return b.At.Compare(a.At) })
	for i, c := range cs {
		off := func(part string) bool { return slices.Contains(f.Off, part) || slices.Contains(c.Off, part) }
		if !off(PartSkills) && !off(PartMCP) {
			continue
		}
		agents := make([]HereAgent, len(c.Agents))
		for j, a := range c.Agents {
			if a.Shape != nil {
				sh := *a.Shape
				if off(PartSkills) {
					sh.Skills, sh.SkillsAlso = "", nil
				}
				if off(PartMCP) {
					sh.MCP, sh.MCPVia = "", ""
				}
				a.Shape = &sh
			}
			agents[j] = a
		}
		cs[i].Agents = agents
	}
	return cs
}

// away is one agent the other computers have: its name and shape from the
// newest record naming it, and every computer it is on.
type away struct {
	HereAgent
	on []string
}

// awayAgents are the agents on the other computers, in their records'
// order, but those in skip (listed here already).
func awayAgents(skip func(id string) bool) []away {
	var out []away
	at := map[string]int{}
	for _, c := range elsewhere() {
		name := c.Name
		if name == "" {
			name = c.ID
		}
		for i, a := range c.Agents {
			if i >= maxElsewhere {
				break
			}
			if a.ID == "" || a.Shape == nil || skip(a.ID) {
				continue
			}
			if j, ok := at[a.ID]; ok {
				if !slices.Contains(out[j].on, name) {
					out[j].on = append(out[j].on, name)
				}
				continue
			}
			at[a.ID] = len(out)
			out = append(out, away{HereAgent: a, on: []string{name}})
		}
	}
	return out
}

// elsewhereViews are the other computers' agents as the page lists them,
// but those it lists already: by their shape, as a stopped distro's are
// (asleepView).
func (l *Library) elsewhereViews(listed []AgentView) []AgentView {
	here := map[string]bool{}
	for _, v := range listed {
		here[v.ID] = true
	}
	var out []AgentView
	for _, a := range awayAgents(func(id string) bool { return here[id] }) {
		sh := a.Shape
		av := AgentView{ID: a.ID, Name: a.Name, Icon: a.Icon, Elsewhere: a.on,
			Instructions: sh.Instructions, MCP: sh.MCP, Skills: sh.Skills, SkillsAlso: sh.SkillsAlso, MCPVia: sh.MCPVia,
			NoSSE: sh.NoSSE, NoRemote: sh.NoRemote, NoEnvRefs: sh.NoEnvRefs, ToolsOff: sh.ToolsOff, Startup: sh.Startup, CommandsOnly: sh.CommandsOnly}
		if l.MCPHub && !sh.NoRemote && l.server(HubEntry) != nil && slices.ContainsFunc(l.MCP, func(s *Server) bool { return inHub(s, a.ID) }) {
			av.Hub = hubTaken
		}
		out = append(out, av)
	}
	awayTwins(out)
	twinsHere(listed, out)
	return out
}

// twinsHere makes twins of an agent on another computer and one listed
// here when, on that computer, the two read one skills folder or MCP file
// (ggbr on Discord: Antigravity on Windows, the Mac syncing the library
// with Antigravity and agy). The Mac's Antigravity is listed as this
// computer's, its ticks the same ticks, so the Mac's agy was a chip of
// its own, the second Antigravity icon on every Skills row, and the two
// were one choice all the same: the Mac gives agy what Antigravity has,
// and Antigravity what agy has (twinsWhole). listed is changed in place.
func twinsHere(listed, away []AgentView) {
	at := map[string]int{}
	for i, v := range listed {
		if !v.Gone && !v.Remote && v.Elsewhere == nil && v.Asleep == "" {
			at[v.ID] = i
		}
	}
	isAway := map[string]int{}
	for i, v := range away {
		isAway[v.ID] = i
	}
	link := func(a, b *[]string, aID, bID string) {
		if !slices.Contains(*a, bID) {
			*a = append(*a, bID)
		}
		if !slices.Contains(*b, aID) {
			*b = append(*b, aID)
		}
	}
	for _, c := range elsewhere() {
		for _, x := range c.Agents {
			i, ok := isAway[x.ID]
			if !ok || x.Shape == nil {
				continue
			}
			for _, y := range c.Agents {
				j, ok := at[y.ID]
				if !ok || y.Shape == nil {
					continue
				}
				a, h := &away[i], &listed[j]
				if a.Skills != "" && h.Skills != "" && x.Shape.Skills != "" && x.Shape.Skills == y.Shape.Skills && !strings.HasSuffix(filepath.ToSlash(x.Shape.Skills), "/.agents/skills") {
					link(&a.SameSkills, &h.SameSkills, a.ID, h.ID)
				}
				if a.MCP != "" && h.MCP != "" && x.Shape.MCP != "" && x.Shape.MCP == y.Shape.MCP {
					link(&a.SameMCP, &h.SameMCP, a.ID, h.ID)
				}
			}
		}
	}
}

// awayHere is, for each agent on another computer not listed here, the
// agents listed here (here) that it shares its instructions file with on
// that computer: its row there is theirs here (instructionsView).
func awayHere(here func(string) bool) map[string][]string {
	out := map[string][]string{}
	for _, c := range elsewhere() {
		for _, x := range c.Agents {
			if x.Shape == nil || x.Shape.Instructions == "" || here(x.ID) {
				continue
			}
			for _, y := range c.Agents {
				if y.Shape != nil && here(y.ID) && y.Shape.Instructions == x.Shape.Instructions && !slices.Contains(out[x.ID], y.ID) {
					out[x.ID] = append(out[x.ID], y.ID)
				}
			}
		}
	}
	return out
}

// awayTwins fills SameSkills and SameMCP among the other computers'
// agents, as sameWith does for this computer's: two there that read one
// skills folder or MCP file (Antigravity's app and agy, ggbr on
// Discord) are one chip here too, given and taken together. The shared
// ~/.agents/skills is no twin's folder, as it isn't here.
func awayTwins(vs []AgentView) {
	shared := func(p string) bool {
		return strings.HasSuffix(filepath.ToSlash(p), "/.agents/skills")
	}
	for i := range vs {
		for j := range vs {
			a, b := &vs[i], vs[j]
			if i == j || a.ID == b.ID || !slices.Equal(a.Elsewhere, b.Elsewhere) {
				continue
			}
			if a.Skills != "" && a.Skills == b.Skills && !shared(a.Skills) {
				a.SameSkills = append(a.SameSkills, b.ID)
			}
			if a.MCP != "" && a.MCP == b.MCP {
				a.SameMCP = append(a.SameMCP, b.ID)
			}
		}
	}
}

// elsewhereInstructions are the other computers' agents as the
// Instructions page lists them: at the file their computer has them read,
// switched on as the library has it; the file isn't read. here says
// whether an agent is this computer's (listed as its own, or keeping no
// instructions here).
func (l *Library) elsewhereInstructions(here func(string) bool) []AgentInstructions {
	var out []AgentInstructions
	for _, a := range awayAgents(here) {
		if a.Shape.Instructions == "" {
			continue
		}
		out = append(out, AgentInstructions{Agent: a.ID, Name: a.Name, Icon: a.Icon, Path: a.Shape.Instructions,
			On: slices.Contains(l.Instructions.Agents, a.ID), Extra: readText(extraPath(a.ID)), Elsewhere: a.on})
	}
	return out
}

// elsewhereSubagents are the other computers' agents as the Subagents
// page lists them: at the folder their computer has, taking what their
// kind's subagents take; here as for elsewhereInstructions.
func elsewhereSubagents(here func(string) bool) []SubagentAgentView {
	var out []SubagentAgentView
	for _, a := range awayAgents(here) {
		kind, _, _ := strings.Cut(a.ID, "@")
		if a.Shape.Subagents == "" || !slices.Contains(SubagentAgents, kind) {
			continue
		}
		av := SubagentAgentView{ID: a.ID, Dir: a.Shape.Subagents, Elsewhere: a.on}
		if sp, _ := subagentSpecOf(&Target{Agent: &agent.Agent{ID: kind}}); sp != nil {
			av.Skills, av.MCP, av.Model, av.Effort = sp.skills, sp.mcp, sp.model, sp.effort
		}
		out = append(out, av)
	}
	return out
}

// elsewhereTakes is whether id, an agent on another computer and not on
// this one, can be given kind there.
func elsewhereTakes(id, kind string) bool {
	for _, a := range awayAgents(func(string) bool { return false }) {
		if a.ID == id {
			sh := a.Shape
			return kind == "instructions" && sh.Instructions != "" || kind == "mcp" && sh.MCP != "" || kind == "skills" && sh.Skills != ""
		}
	}
	return false
}

// onHere is whether an agent is one of these: this computer's own.
func onHere(targets []*Target, asleep []*agent.Agent) func(string) bool {
	in := map[string]bool{}
	for _, t := range targets {
		in[t.Agent.ID] = true
	}
	for _, a := range asleep {
		in[a.ID] = true
	}
	return func(id string) bool { return in[id] }
}
