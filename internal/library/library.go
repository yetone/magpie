// Package library keeps what every agent should know, once: the
// instructions each reads before a conversation, the MCP servers it can
// call and the skills it can load. magpie writes them into each agent's own
// files in that agent's own format, and takes back only what it wrote —
// whatever else is in those files stays as it was.
package library

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/capre"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// Library is library.json: what magpie keeps, and which agents get it.
type Library struct {
	Instructions Instructions `json:"instructions"`
	MCP          []*Server    `json:"mcp"`
	Skills       []*Skill     `json:"skills"`
	// Projects are folders whose agents get some of the skills there
	Projects []*Project `json:"projects,omitempty"`
	// Hooks are commands the agents ticked for each run at a point of
	// their turn (hooks.go, #1790)
	Hooks []*Hook `json:"hooks,omitempty"`
	// Env are the environment variables the agents ticked for each are
	// given in their own settings (env.go)
	Env []*EnvVar `json:"env,omitempty"`
	// Subagents are agents of their own the agents ticked for each can
	// hand a task to (subagents.go, #2283)
	Subagents []*Subagent `json:"subagents,omitempty"`
	// Commands are slash commands the agents ticked for each are given
	// (commands.go)
	Commands []*Command `json:"commands,omitempty"`
	// Rules are files of guidance given to the agents ticked for each,
	// in their own folder of rules (rules.go)
	Rules []*Rule `json:"rules,omitempty"`
	// Plugins are the Claude Code plugins kept as one item each: its
	// skills, servers, hooks and subagents are the items above marked
	// with its name (plugin.go)
	Plugins []*Plugin `json:"plugins,omitempty"`
	// Applied is what magpie wrote into each agent, so that what it takes
	// away is only ever its own.
	Applied map[string]*Applied `json:"applied,omitempty"`
	// Away are other computers' servers by the name of one kept to this
	// computer here (Server.Local), as a sync last brought them: never
	// given to an agent here, and carried on as they came, so a sync from
	// here takes them from nobody (carry.go)
	Away []*Server `json:"away,omitempty"`
	// Icons are the icons of the servers added from the market, by what
	// each runs, for the page to show them by
	Icons map[string]string `json:"icons,omitempty"`
	// SkillGroups are the groups the user made of some skills on the
	// page, each shown as a group of its own (#791)
	SkillGroups []*SkillGroup `json:"skillGroups,omitempty"`
	// CopySkills gives the agents copies of their skills rather than links
	// to the library's, and SkillHow is an agent's own way over it, link or
	// copy (#896, skill_how.go)
	CopySkills bool              `json:"copySkills,omitempty"`
	SkillHow   map[string]string `json:"skillHow,omitempty"`
	// SharedSkills puts every skill on here in ~/.agents/skills too, as
	// magpie's link to the library's folder, for every agent and tool
	// that reads it (usrname1833, skills_shared.go). This computer's
	// own: Collect doesn't carry it
	SharedSkills bool `json:"sharedSkills,omitempty"`
	// AutoUpdateSkills fetches again by itself each skill its GitHub or
	// git repository has changed (0xYaCo on X, skill_autoupdate.go). This
	// computer's own: Collect doesn't carry it
	AutoUpdateSkills bool `json:"autoUpdateSkills,omitempty"`
	// SkillOwnWay is how an agent's own skill by a library skill's name
	// is settled: OwnKeep, OwnLibrary, or OwnAsk ("" until the user
	// chooses; #9872, skill_ownway.go). This computer's own: Collect
	// doesn't carry it
	SkillOwnWay string `json:"skillOwnWay,omitempty"`
	// MCPHub gives each agent that can reach it magpie's one MCP server,
	// which hands each call on to the library's servers ticked for it, in
	// place of their own entries (#2679, mcp_hub.go)
	MCPHub bool `json:"mcpHub,omitempty"`
	// RemoteAgents are the agents not on this computer that connected to
	// the router at their own address from another one (remote_agents.go):
	// a magpie in Docker has none of its own. This computer's own:
	// Collect doesn't carry it
	RemoteAgents []string `json:"remoteAgents,omitempty"`
	// RemoteSeen is when each of RemoteAgents last connected, RFC 3339
	// (remote_agents.go): one not seen for remoteFor is no longer
	// listed. A string, so a stamp that can't be read is one value
	// unknown, not a library that can't be. This computer's own
	RemoteSeen map[string]string `json:"remoteSeen,omitempty"`
	// removed are the plugins this change takes out, whose folders are
	// still there while the agents' files are written (pluginHookLeft)
	removed map[string]bool
	// SkillRouter gives each agent that can take it magpie's one skill,
	// magpie-skills, listing the library's skills ticked for it, in place
	// of a link of each (skill_router.go). This computer's own: Collect
	// doesn't carry it
	SkillRouter bool `json:"skillRouter,omitempty"`
	// SkillRouterName is the name the user gave that one skill in place
	// of magpie-skills (qingnianxiaozhe on X: skills-hub); "" for
	// RouterSkill. This computer's own, as the switch is
	SkillRouterName string `json:"skillRouterName,omitempty"`
	// PluginsOffered are the plugins (plugin.Name) given a server of their
	// tools, for one the user removed not to come back (plugin_tools.go)
	PluginsOffered []string `json:"pluginsOffered,omitempty"`
	// BridgesOffered are the Remote magpies (provider ids) whose MCP
	// router was given a server, for one the user removed not to come
	// back (bridge_mcp.go)
	BridgesOffered []string `json:"bridgesOffered,omitempty"`
	// ArtifactsOffered is set when a Sync of 11-24 gave Magpie Artifacts
	// to the agents unasked, and ArtifactsWithdrawn once a later one took
	// it back (artifacts.go)
	ArtifactsOffered   bool `json:"artifactsOffered,omitempty"`
	ArtifactsWithdrawn bool `json:"artifactsWithdrawn,omitempty"`
	// BridgesOn are the Remote magpies (provider ids) the user asked to
	// give their router a server, in the editor's switch (bridge_mcp.go)
	BridgesOn []string `json:"bridgesOn,omitempty"`
	// BorrowOn are the Remote magpies (provider ids) whose Library's
	// skills and prompts this computer uses, and Borrowed what it took
	// from each (borrow.go). This computer's own: Collect doesn't carry
	// either.
	BorrowOn []string             `json:"borrowOn,omitempty"`
	Borrowed map[string]*Borrowed `json:"borrowed,omitempty"`
	// SeenSkills are, by repository and ref ("owner/repo@ref", or a git
	// address and ref), or by a folder the user added ("folder:<path>"),
	// the folders of skills there the page has offered: picked or not at
	// install, or set aside after a check. A check offers only the others
	// as new (skillnew.go).
	SeenSkills map[string][]string `json:"seenSkills,omitempty"`
	// WholeDirs are, by SeenSkills' keys, the folders there the user took
	// whole: two or more of a folder's skills picked in one install from
	// the picker, which left none of it out (tookWhole). An update takes
	// in by itself the skills such a folder adds later (takesAll).
	// Separate installs that come to cover a folder, the market's one
	// skill at a time among them, never make one (#9244). This computer's
	// own, as SeenSkills is.
	WholeDirs map[string][]string `json:"wholeDirs,omitempty"`
	// FoundLeft are the skills found in the agents that the user left
	// where they are when the page offered to take them over: not offered
	// as new again (skill_takeover.go). This computer's own: Collect
	// doesn't carry it
	FoundLeft []string `json:"foundLeft,omitempty"`
	// FoundSkip are the agents the user left out of finding skills in the
	// agents (foundSkills, windy on Discord): none of their skills is
	// listed under the agents' own or offered to take over. None by
	// default. This computer's own, as FoundLeft is
	FoundSkip []string `json:"foundSkip,omitempty"`
	// kept is where a change put what it kept aside before the sync, for
	// the sync to keep the agents' files beside it
	kept *backups
	// hashes are the library's skills' hashes as this change read them
	// (libHash); one taken from an agent's edit is read again
	hashes map[string]string
	// specNames are the names skills are given under in an agent that
	// takes only the spec's (agentNames), read once for a change
	specNames map[string]string
	// untouched are the agents' copies takeEdits found unchanged since
	// magpie made them, for the sync not to look through them again
	untouched map[string]bool
	// subsWere are the sub-rules' texts before the change being saved, by
	// set and name (rememberSubs)
	subsWere map[string]string
	// subClash are the agents' files of sub-rules that changed in the same
	// lines as the library's text did, by path, with which way it is
	// (takeInstrEdits), for the sync to say so
	subClash map[string]string
	// blockedSkills are copies takeEdits couldn't scan, kept in place for
	// this sync rather than replaced or removed. Keys are physical paths.
	blockedSkills map[string]bool
	// stored are the skills this sync made sure of in a WSL distro's
	// store, by path (storeSkill), with what went wrong
	stored map[string]error
	// olds are the old copies of skills found in each folder this
	// change looked in, by skill (skills_old.go)
	olds map[string]map[string][]string
	// instrFiles are the agents' instructions files as instrFile found
	// them this change, by path, and instrStats those that are there
	instrFiles map[string]string
	instrStats []instrStat
	// draft is the page's texts not saved yet, which a preview reads in
	// place of those kept (instr_pack.go); nil everywhere else
	draft *instrDraft
	// api is the instructions read or saved through the management API,
	// where the texts kept in a file of the user's stay magpie's to manage
	// (instr_api.go)
	api bool
	// from is the file it was read from, and save writes there: a sync or
	// a read holds what it read through slow work (an agent's files in
	// WSL, a remote magpie that doesn't answer), and with the file named
	// again at the save, one begun before the folder of magpie's files
	// changed wrote its library over the new folder's (#8960)
	from string
	// raw holds the bytes read from from, so save skips rewriting the file
	// when a step left library.json byte-for-byte unchanged
	raw []byte
	// renamed is the servers this change gave a new name, old to new
	renamed map[string]string
	// bg marks a background KeepLinked sync so project scans use fewer workers
	bg bool
	// cacheMu guards hashes and specNames consistently across serial and
	// concurrent paths; during syncProjects fan-out, specNames is read-only
	// after pre-warm and libHash accesses hashes under cacheMu
	cacheMu sync.Mutex
	// syncSem limits total active workers across syncProjects and nested syncTrees
	syncSem chan struct{}
	// syncTargets and syncEveryTarget cache Targets()/everyTarget() for the
	// duration of syncProjects so concurrent project workers never rebuild
	// targets or trigger user-wide migrations (e.g. piMove) in parallel
	syncTargets        []*Target
	hasSyncTargets     bool
	syncEveryTarget    []*Target
	hasSyncEveryTarget bool
}

// Instructions are the shared texts, and for each agent whether it gets
// them and what it gets besides (kept in files beside library.json). The
// shared texts are sets (#106), each switched on or off and given to all
// the agents or some of them; an agent gets those on for it, in order.
type Instructions struct {
	Agents []string `json:"agents"` // the agents the shared text is written to
	// Sets are the named texts; with none kept there is the one magpie
	// always had, "default"
	Sets []InstrSet `json:"sets,omitempty"`
	// Active was the one set the agents got before each set had a switch
	// of its own (Each). It is still written, the first set on, for a
	// magpie from before to read; "" is "default".
	Active string `json:"active,omitempty"`
	// Each says the sets' own switches (InstrSet.On) are what is on. A
	// library or bundle without it is from before them, and its Active
	// set is the one on (each).
	Each bool `json:"each,omitempty"`
	// NoMemory leaves memory's digest (memory.Digest) out of what the
	// agents are written; by default it follows the shared text
	NoMemory bool `json:"noMemory,omitempty"`
	// TakeEdits takes what an agent changes in magpie's part of its file
	// into the texts by itself (instr_take.go); by default it waits there
	// for the page's Take into the library
	TakeEdits bool `json:"takeEdits,omitempty"`
}

// InstrSet is one set of shared instructions: its text is in its own file.
type InstrSet struct {
	ID   string `json:"id"`
	Name string `json:"name"` // "" for the first, which the page calls Default
	// File is a file of the user's own the set's text is kept in instead,
	// read each time and written when the set is saved: one shared file
	// such as ~/.agents/AGENTS.md, kept by hand or by another tool.
	File string `json:"file,omitempty"`
	// On is whether the agents get it; Agents, the ones of the agents
	// switched on that do, none being every one (FremontDango on Discord:
	// instructions in parts, each with its switch and its agents, as
	// skills are).
	On     bool     `json:"on,omitempty"`
	Agents []string `json:"agents,omitempty"`
	// Picked says Agents are the agents it was given to, none or every one
	// switched on among them: an agent switched on later gets it only when
	// given it (CyberCaius on Discord: a set switched on beside another
	// went to every agent, and an agent switched on to every set for
	// every one).
	Picked bool `json:"picked,omitempty"`
	// Subs are the set's sub-rules, by their path in the set ("testing.md",
	// "guides/style.md"): each a file of its own beside its main text,
	// kept in instruction-sets/<id>/, and written beside the agent's file
	// rather than into it, linked from the main text (instr_pack.go;
	// 噜噜噜~ on Discord)
	Subs []string `json:"subs,omitempty"`
	// SubLocked names the sub-rules in Subs locked against accidental edits,
	// moves or removal until unlocked (噜噜噜~ on Discord).
	SubLocked []string `json:"subLocked,omitempty"`
}

// Applied is what magpie last wrote into one agent.
type Applied struct {
	Instructions bool     `json:"instructions,omitempty"`
	InstrHash    string   `json:"instrHash,omitempty"` // of the part last written
	MCP          []string `json:"mcp,omitempty"`
	// Managed are the servers magpie put in Claude Desktop's profile's
	// managedMcpServers (desktop_managed.go): an entry by another name
	// there is the user's
	Managed []string `json:"managed,omitempty"`
	Skills  []string `json:"skills,omitempty"`
	// ToolsOff are, for each server, the tools magpie put in the list its
	// entry has of those the agent leaves out; ToolRules the rules beside
	// the servers magpie added to leave tools out (Claude Code's deny
	// rules, OpenCode's tools keys). Neither holds one the user had.
	ToolsOff  map[string][]string `json:"toolsOff,omitempty"`
	ToolRules []string            `json:"toolRules,omitempty"`
	// ArtifactOwn: the user took magpie's deny of Claude Code's own
	// Artifact out of its settings.json while Magpie Artifacts was given
	// to it. The tool is theirs, and no Sync writes the deny again until
	// the server is no longer ticked for the agent (artifacts.go).
	ArtifactOwn bool `json:"artifactOwn,omitempty"`
	// Hooks are the entries magpie wrote into the agent's hooks, each
	// exactly as written: one changed since is the user's (hooks.go)
	Hooks []HookEntry `json:"hooks,omitempty"`
	// Env are the variables magpie wrote into the agent's settings, with
	// their values: one there with another value since is the user's
	Env []EnvEntry `json:"env,omitempty"`
	// Subagents are the files magpie wrote for the subagents, each with
	// the hash of what it wrote: one changed since is the user's
	Subagents []SubagentFile `json:"subagents,omitempty"`
	// Commands are the files magpie wrote for the slash commands, kept as
	// Subagents are
	Commands []SubagentFile `json:"commands,omitempty"`
	// Rules are the files magpie wrote for the rules, kept as Subagents
	// are
	Rules []SubagentFile `json:"rules,omitempty"`
	// InstrFiles are the sub-rules' files magpie wrote beside the agent's
	// instructions file (instr_pack.go), kept as Subagents are
	InstrFiles []SubagentFile `json:"instrFiles,omitempty"`
	// Startup is, for each server, the startup timeout magpie wrote in its
	// entry (Codex's startup_timeout_sec): one there other than this is
	// the user's
	Startup map[string]float64 `json:"startup,omitempty"`
	// Calls is, for each server, the tool timeout magpie wrote in its
	// entry, in the entry's unit (callKeys): one there other than this is
	// the user's
	Calls map[string]float64 `json:"calls,omitempty"`
	// Direct are, for each server, the tools magpie declared whole in Pi's
	// entry (its toolExposure, piDirect): one there other than these is the
	// user's
	Direct map[string][]string `json:"direct,omitempty"`
	// Own is, for each server whose entry magpie took out of the agent's
	// file, what the user had added to it, given back with the entry when
	// the server is on again (own_fields.go)
	Own map[string]map[string]any `json:"own,omitempty"`
	// Picked are the skills magpie picked in the agent's own list of
	// those it uses (LiveAgent's skills-settings.json, liveagent.go): one
	// the user unpicked since stays unpicked
	Picked []string `json:"picked,omitempty"`
	// Router: magpie put the skill router's entry, magpie-skills or the
	// name the user gave it (routerName), in the agent's skills folder
	Router bool `json:"router,omitempty"`
	// RouterUnnamed is how many of the skills the router lists its
	// description had no room to name (routerDesc): the agent finds them
	// only in its SKILL.md
	RouterUnnamed int `json:"routerUnnamed,omitempty"`
	// RouterRules are the rules magpie put in Claude Code's
	// permissions.allow so it reads a listed skill without asking.
	RouterRules []string `json:"routerRules,omitempty"`
	// RouterCommands are the slash commands magpie wrote for the skills
	// the router lists (routerCommands), kept as Commands are
	RouterCommands []SubagentFile `json:"routerCommands,omitempty"`
}

// empty is whether a holds nothing magpie wrote: a sync that only looked
// at an agent — its hooks, its subagents, its MCP file, with nothing of
// the library's to give it — makes no record, and a save drops the entry
// it looked at the agent through (#4247).
func (a *Applied) empty() bool {
	return !a.Instructions && a.InstrHash == "" && len(a.MCP) == 0 && len(a.Managed) == 0 && len(a.Skills) == 0 &&
		len(a.ToolsOff) == 0 && len(a.ToolRules) == 0 && !a.ArtifactOwn && len(a.Hooks) == 0 && len(a.Env) == 0 &&
		len(a.Subagents) == 0 && len(a.Commands) == 0 && len(a.Rules) == 0 && len(a.InstrFiles) == 0 && len(a.Startup) == 0 && len(a.Calls) == 0 && len(a.Direct) == 0 && len(a.Own) == 0 && len(a.Picked) == 0 && !a.Router && len(a.RouterRules) == 0 && len(a.RouterCommands) == 0
}

var mu lock // one change at a time, from the page or the CLI's process

// savedMu guards only the saved bytes, so the gateway can read them while
// a sync holds mu to write an agent's files, including slow WSL folders
var savedMu sync.RWMutex

// lock is a mutex that counts the times it was taken, for Sync to tell
// whether anything held it between two of its steps.
type lock struct {
	sync.Mutex
	held uint64
}

func (m *lock) Lock() {
	m.Mutex.Lock()
	m.held++
}

// Dir is where the library's own files are: the instructions and the skills.
func Dir() string { return filepath.Join(settings.Dir(), "library") }

func path() string { return filepath.Join(settings.Dir(), "library.json") }

// file is the file l was read from, or path() for one made in memory.
func (l *Library) file() string {
	if l.from != "" {
		return l.from
	}
	return path()
}

func readSaved() (*Library, error) {
	l := &Library{from: path()}
	savedMu.RLock()
	b, err := edit.Read(l.from)
	savedMu.RUnlock()
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, l); err != nil {
			return nil, fmt.Errorf("%s: %w", l.from, err)
		}
		l.raw = bytes.Clone(b)
	}
	return l, nil
}

// hubOn is whether the saved library has the MCP hub on (MCPHub), read
// once each time the file changes. The gateway asks it on every request
// to the hub, and reading the whole library for it each time was 30 MB
// of what a live magpie allocated in 35 minutes.
func hubOn() bool {
	savedMu.RLock()
	defer savedMu.RUnlock()
	on, err := filememo.ReadNow("library mcp hub", path(), func(b []byte) (bool, error) {
		var l struct {
			MCPHub bool `json:"mcpHub"`
		}
		if b = edit.TrimBOM(b); len(b) == 0 {
			return false, nil
		}
		err := json.Unmarshal(b, &l)
		return l.MCPHub, err
	})
	return err == nil && on
}

func load() (*Library, error) {
	l, err := readSaved()
	if err != nil {
		return nil, err
	}
	if l.Applied == nil {
		l.Applied = map[string]*Applied{}
	}
	// the set on before each had a switch of its own (instructions.go)
	l.Instructions.each()
	l.heal()           // magpie's own servers run this computer's magpie (self_here.go)
	l.carryTwin()      // Claude Magpie keeps what it was given as Claude Desktop (desktop_twin.go)
	l.healPluginRefs() // a plugin's parts that still name its variables (plugin_env.go)
	l.healHookArgs()   // a plugin's hooks kept without their args (plugin_hook_args.go)
	l.strayPiBack()    // a project's Pi sources v0.1.4702 read as "package" and "extension" (project_shapes.go)
	l.leaveUsersOut()  // a token typed as an address's user name (skill_from.go, #8178)
	l.liftModels()     // a subagent's model its front matter named (subagent_import.go)
	l.stampRemote()    // a remote agent recorded before RemoteSeen, seen now (remote_agents.go)
	for _, p := range l.Projects {
		l.pruneSkillsOff(p) // a project's off of a skill no longer on for that agent (project_scope.go, #8592)
	}
	noteRouterName(l) // the router's skill's name, for the Sessions page (skill_router.go)
	return l, nil
}

func (l *Library) save() error {
	sort.Slice(l.MCP, func(i, j int) bool { return l.MCP[i].Name < l.MCP[j].Name })
	// a paused server given an agent, however, is on again
	for _, s := range l.MCP {
		if len(s.Agents) > 0 {
			s.Hidden, s.Paused = false, nil
		}
	}
	sort.Slice(l.Skills, func(i, j int) bool { return l.Skills[i].Name < l.Skills[j].Name })
	sort.Slice(l.Projects, func(i, j int) bool { return l.Projects[i].Dir < l.Projects[j].Dir })
	sort.Slice(l.Hooks, func(i, j int) bool { return l.Hooks[i].Name < l.Hooks[j].Name })
	for _, h := range l.Hooks {
		h.Agents = orNone(h.Agents)
	}
	sort.Slice(l.Env, func(i, j int) bool { return l.Env[i].Name < l.Env[j].Name })
	for _, e := range l.Env {
		e.Agents = orNone(e.Agents)
	}
	sort.Slice(l.Subagents, func(i, j int) bool { return l.Subagents[i].Name < l.Subagents[j].Name })
	for _, s := range l.Subagents {
		s.Agents = orNone(s.Agents)
	}
	sort.Slice(l.Commands, func(i, j int) bool { return l.Commands[i].Name < l.Commands[j].Name })
	for _, c := range l.Commands {
		c.Agents = orNone(c.Agents)
	}
	sort.Slice(l.Rules, func(i, j int) bool { return l.Rules[i].Name < l.Rules[j].Name })
	for _, r := range l.Rules {
		r.Agents = orNone(r.Agents)
	}
	// an entry with nothing in it is no record of what magpie wrote, and
	// is not kept: a sync that only looked at an agent used to leave one
	// behind, one per agent, and the write its save brought into a file
	// otherwise unchanged was caught red by a test of the CLI's (#4247)
	for id, a := range l.Applied {
		a.dropOwn(l, nil)
		if a.empty() {
			delete(l.Applied, id)
			continue
		}
		sort.Strings(a.MCP)
		sort.Strings(a.Skills)
	}
	// a skill or server on no agent is on none, [] not null: a list sorted
	// with slices.Sorted, or cloned, from an empty one is nil (#1217)
	for _, s := range l.Skills {
		s.Agents = orNone(s.Agents)
	}
	for _, s := range l.MCP {
		s.Agents = orNone(s.Agents)
	}
	sort.Slice(l.Away, func(i, j int) bool { return l.Away[i].Name < l.Away[j].Name })
	l.Instructions.Agents = orNone(l.Instructions.Agents)
	l.Instructions.Active = l.firstOn() // for a magpie from before Each
	l.leaveUsersOut()
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	out := append(b, '\n')
	if len(l.raw) > 0 && bytes.Equal(l.raw, out) && !l.hasReshaped() {
		noteRouterName(l)
		return nil
	}
	to := l.file()
	if err := l.reshapedCopy(); err != nil {
		return fmt.Errorf("keeping %s before writing it in magpie's shape: %w", to, err)
	}
	savedMu.Lock()
	defer savedMu.Unlock()
	if err := writeLibrary(to, out); err != nil {
		return err
	}
	l.raw = out
	noteRouterName(l)
	return nil
}

// writeLibrary is edit.WritePrivate, since a server's env, headers and
// client secret are in it; tests swap it to count saves.
var writeLibrary = edit.WritePrivate

func (l *Library) applied(agent string) *Applied {
	a := l.Applied[agent]
	if a == nil {
		a = &Applied{}
		l.Applied[agent] = a
	}
	return a
}

func (l *Library) server(name string) *Server {
	for _, s := range l.MCP {
		if s.Name == name {
			return s
		}
	}
	return nil
}

func (l *Library) skill(name string) *Skill {
	for _, s := range l.Skills {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// A name is what a server or a skill is called in every agent's file, and
// a skill's folder: it has to be a bare key in TOML and a plain file name.
var nameRe = capre.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`, 64)

func checkName(kind, name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%s name %q: use letters, digits, - and _ only", kind, name)
	}
	return nil
}

// An agent's id is a name, or one in a WSL distro's
// (codex@wsl:Ubuntu-24.04): distroRe is the distro's name. Either can be
// one of the agent's profiles, agent#profile (claude#magpie-desktop, a
// Claude Code config folder; hermes#work, omp#work; orca#reviewer, a bot
// of Orca's): the Library's pages show those as agents of their own, so
// every route that takes an agent takes them (@AXmake110 on X: a plugin couldn't be turned off for
// claude#magpie-desktop). distroRe is the profile's name too: a plain
// file name, as the id names files of the agent's (fileName).
var distroRe = capre.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`, 64)

func checkAgent(id string) error {
	name, distro, wsl := strings.Cut(id, "@wsl:")
	name, profile, prof := strings.Cut(name, "#")
	if !nameRe.MatchString(name) || prof && !distroRe.MatchString(profile) || wsl && !distroRe.MatchString(distro) {
		return fmt.Errorf("agent %q: not an agent's id", id)
	}
	return nil
}

// fileName is an agent's id as the name of a file or folder of its:
// Windows has no colon in one, so a WSL agent's is codex@wsl.Ubuntu.
func fileName(id string) string { return strings.Replace(id, "@wsl:", "@wsl.", 1) }

// agentOfFile is the agent's id a fileName is of.
func agentOfFile(name string) string { return strings.Replace(name, "@wsl.", "@wsl:", 1) }

// set turns id on or off in a list of agent ids, which stays sorted.
func set(list []string, id string, on bool) []string {
	i := slices.Index(list, id)
	switch {
	case on && i < 0:
		list = append(list, id)
		sort.Strings(list)
	case !on && i >= 0:
		list = slices.Delete(list, i, i+1)
	}
	return list
}

// change runs f on the library under the lock, saves it, and writes what
// changed into the agents. The processes of a server taken out are ended
// after, with the lock let go (mcp_reap.go).
func change(f func(l *Library) error) (*Result, error) {
	return changeAs(f, false)
}

// changeMCP is change for one to the MCP servers alone (their agents,
// settings, tools), which writes only the agents' MCP files: the servers'
// entries, the router's, the tool rules beside them, and the projects'.
// A whole sync went through every agent's skills too, copies hashed and
// all, and on Windows ticking Magpie Artifacts on ~30 agents said Saving…
// for about a minute (zysicyj on X). Should f, or what change does after
// it, have changed anything else, every agent is written as change does.
func changeMCP(f func(l *Library) error) (*Result, error) {
	return changeAs(f, true)
}

func changeAs(f func(l *Library) error, mcp bool) (*Result, error) {
	res, err := changeLocked(f, mcp)
	if res != nil && len(res.dropped) > 0 {
		ending(res.dropped)
	}
	return res, err
}

func changeLocked(f func(l *Library) error, mcp bool) (*Result, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return nil, err
	}
	// what a subagent's file says first, for f to change that
	l.followSubagentFiles()
	var was []byte
	if mcp {
		was = l.beyondMCP()
	}
	if err := f(l); err != nil {
		return nil, err
	}
	l.foldBeside() // a skill that went in beside itself (skill_beside.go)
	l.settleAway()
	l.heal() // a server f brought in, from another computer too
	if err := l.save(); err != nil {
		return nil, err
	}
	pruneServerIcons(l) // a server's own icon it no longer has (server_icon.go)
	var res *Result
	if mcp && was != nil && bytes.Equal(was, l.beyondMCP()) {
		res = l.syncMCPOnly()
	} else {
		res = l.sync()
	}
	// a plugin given to or taken from an agent with plugins of its own
	// is installed or taken out there in the background (plugin_native.go)
	l.kickNative()
	return res, l.save()
}

// beyondMCP is the library but for its MCP servers and what goes with
// them, as saved: a change to the servers alone leaves it as it was. Nil
// when it can't be told.
func (l *Library) beyondMCP() []byte {
	mcp, away, projects, applied, icons := l.MCP, l.Away, l.Projects, l.Applied, l.Icons
	mcpHub, bridgesOn, bridgesOffered, pluginsOffered := l.MCPHub, l.BridgesOn, l.BridgesOffered, l.PluginsOffered
	remoteAgents, remoteSeen := l.RemoteAgents, l.RemoteSeen
	artifactsOffered, artifactsWithdrawn := l.ArtifactsOffered, l.ArtifactsWithdrawn
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		l.MCP, l.Away, l.Projects, l.Applied, l.Icons = mcp, away, projects, applied, icons
		l.MCPHub, l.BridgesOn, l.BridgesOffered, l.PluginsOffered = mcpHub, bridgesOn, bridgesOffered, pluginsOffered
		l.RemoteAgents, l.RemoteSeen = remoteAgents, remoteSeen
		l.ArtifactsOffered, l.ArtifactsWithdrawn = artifactsOffered, artifactsWithdrawn
	}
	defer restore()
	l.MCP, l.Away, l.Projects, l.Applied, l.Icons = nil, nil, nil, nil, nil
	l.MCPHub, l.BridgesOn, l.BridgesOffered, l.PluginsOffered = false, nil, nil, nil
	l.RemoteAgents, l.RemoteSeen = nil, nil // magpie writes nothing for them (remote_agents.go)
	l.ArtifactsOffered, l.ArtifactsWithdrawn = false, false
	b, err := json.Marshal(l)
	restore()
	if err != nil {
		return nil
	}
	// a subagent's file names the servers it uses that the library has
	// and that are on (renderSubagent): one removed, renamed or turned
	// off changes the file, which the whole sync writes
	for _, s := range l.Subagents {
		for _, n := range s.MCP {
			if x := l.server(n); x != nil && !x.Hidden {
				b = append(b, "\x00"+s.Name+"\x00"+n...)
			}
		}
		// and its tools by the names Claude Code sees (subagent_tools.go),
		// which a server put in the hub or kept direct changes
		for _, n := range l.subagentToolNames(append(slices.Clone(s.Tools), s.Disallowed...)) {
			b = append(b, "\x00"+s.Name+"\x01"+n...)
		}
	}
	return b
}
