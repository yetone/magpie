package library

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/settings"
)

// Result is what a change did to the agents.
type Result struct {
	Changed  []string  `json:"changed"`  // agents whose files were written
	Problems []Problem `json:"problems"` // what couldn't be written, and why
	Backup   string    `json:"backup,omitempty"`
	// Missing are the servers and skills (mcp:<name>, skill:<name>) a
	// profile named that the library no longer has
	Missing []string `json:"missing,omitempty"`
	// Updated and Unupdated are, for an update of every skill, the ones
	// fetched again and the ones that couldn't be (What is skill:<name>)
	Updated   []string  `json:"updated,omitempty"`
	Unupdated []Problem `json:"unupdated,omitempty"`
	// Current is, for an update of one skill or of plugins, those whose
	// fetched files are the ones they already had
	Current []string `json:"current,omitempty"`
	// Gone are, for an update of skills, the ones their sources no longer
	// have: removed there, not failed (skill_gone.go)
	Gone []string `json:"gone,omitempty"`
	// Warned are, for an update of skills or plugins, the ones not updated,
	// or not added, for the warnings that would bring
	// (skill_update_check.go, plugin_update_check.go), and for an install
	// the ones with warnings nobody was shown (install_check.go)
	Warned []HeldUpdate `json:"warned,omitempty"`
	// Unimported are, for skills, servers or hooks brought in together,
	// the ones that couldn't be (What is skill:<name>, mcp:<name> or
	// hook:<key>)
	Unimported []Problem `json:"unimported,omitempty"`
	// Brought is, for hooks brought in from the agents, the library hook
	// each found one's key is now
	Brought map[string]string `json:"brought,omitempty"`
	// Unremoved are, for skills or servers taken out together, the ones
	// that couldn't be (What is skill:<name> or mcp:<name>)
	Unremoved []Problem `json:"unremoved,omitempty"`
	// Unmoved are, for skills handed over from ~/.agents/skills, the ones
	// that couldn't be moved and stay where they were (What is skill:<name>)
	Unmoved []Problem `json:"unmoved,omitempty"`
	// Installed, Had and Skipped are, for skills installed together, the
	// ones added, the ones the library had already from the same source,
	// and the ones left out with why: another skill by that name, the
	// user's, is never written over (What is skill:<name>)
	Installed []string  `json:"installed,omitempty"`
	Had       []string  `json:"had,omitempty"`
	Skipped   []Problem `json:"skipped,omitempty"`
	// Linked are, for skills installed from GitHub, the ones the library
	// had from a folder by that name that now follow GitHub, with its
	// files (skill_link.go); LinkedKept those of them whose own files
	// weren't GitHub's, kept with the backups
	Linked     []string `json:"linked,omitempty"`
	LinkedKept []string `json:"linkedKept,omitempty"`
	// Subagents is, for subagents imported from a repository, what was
	// added, updated, had already, and left as changed here
	Subagents *SubagentsImported `json:"subagents,omitempty"`
	// Commands is, for slash commands imported from the agents, what was
	// added and the library's own given to more agents
	Commands *CommandsImported `json:"commands,omitempty"`
	// dropped are the servers taken out of an agent's config, as it had
	// them, whose processes go once no agent runs them (mcp_reap.go)
	dropped []*Server
	// run are the servers given Codex as the gateway's, which magpie runs
	// for it (mcp_run.go), by name
	run map[string]runSpec
	// mcpOnly: the agents' MCP files alone were written (changeMCP)
	mcpOnly bool
}

// Problem is one thing that couldn't be given to an agent.
type Problem struct {
	Agent string `json:"agent"`
	What  string `json:"what"` // instructions, mcp:<name>, skill:<name>
	Error string `json:"error"`
	// Own is a skill the agent has a folder of its own for, not the
	// library's: the page offers to use the library's or keep the agent's
	Own bool `json:"own,omitempty"`
	// Unfit is an agent that can't take the item by what it is, not a
	// write that failed: Claude Desktop off magpie's gateway and a remote
	// server, an agent with no SSE and an SSE one, one with no hooks and a
	// hook. Its item's row says why; the list of what couldn't be written
	// leaves it out (WaiooT on X: five servers with Claude Desktop ticked
	// on them read as five failures)
	Unfit bool `json:"unfit,omitempty"`
}

// Failed is ps without those an agent can't take by what it is (Unfit):
// the writes that failed.
func Failed(ps []Problem) []Problem {
	out := []Problem{}
	for _, p := range ps {
		if !p.Unfit {
			out = append(out, p)
		}
	}
	return out
}

func (r *Result) changed(agent string) {
	if !slices.Contains(r.Changed, agent) {
		r.Changed = append(r.Changed, agent)
	}
}

func (r *Result) fail(agent, what string, err error) {
	r.Problems = append(r.Problems, Problem{Agent: agent, What: what, Error: err.Error()})
}

// unfit records an agent that can't take what by what it is (Problem.Unfit).
func (r *Result) unfit(agent, what string, err error) {
	r.Problems = append(r.Problems, Problem{Agent: agent, What: what, Error: err.Error(), Unfit: true})
}

// cant records why an agent can't reach a server (mcpFile.supports): unfit,
// unless it is this computer's WSL that wouldn't start magpie, which the
// user mends there (wslUnready).
func (r *Result) cant(agent, what string, err error) {
	if errors.As(err, new(wslUnready)) {
		r.fail(agent, what, err)
		return
	}
	r.unfit(agent, what, err)
}

// sync writes the library into every agent on this machine.
func (l *Library) sync() *Result {
	res := &Result{Changed: []string{}, Problems: []Problem{}}
	l.olds = nil // each folder is read for old copies again (skills_old.go)
	b := l.kept
	if b == nil {
		b = newBackups()
	}
	all := Targets()
	for _, step := range syncSteps(all, l.held(all), b, res) {
		step(l)
	}
	res.Backup = b.dir
	if b.dir != "" {
		pruneBackups()
	}
	runGiven(res.run)
	return res
}

// syncMCPOnly is sync for a change to the MCP servers alone (changeMCP):
// each agent's MCP files, a gone one's too, and the projects', which can
// name the servers; nothing of the skills, instructions or the rest, which
// the change left as they were.
func (l *Library) syncMCPOnly() *Result {
	res := &Result{Changed: []string{}, Problems: []Problem{}, mcpOnly: true}
	b := l.kept
	if b == nil {
		b = newBackups()
	}
	all := Targets()
	l.carryCovered(all) // a plugin's agent that is a client listed already (one_client.go)
	l.twinsWhole(all)
	for _, t := range all {
		func() {
			if claudeCode(t) {
				defer l.claudeAside()()
			}
			defer l.nativeAside(t)()
			l.cindyLeftovers(t, b, res)
			l.syncMCP(t, b, res)
		}()
	}
	for _, t := range l.held(all) {
		l.cindyLeftovers(t, b, res)
		if t.left.mcp {
			l.syncMCP(t, b, res)
		}
	}
	l.syncProjectsWith(res, all, true)
	res.Backup = b.dir
	if b.dir != "" {
		pruneBackups()
	}
	runGiven(res.run)
	return res
}

// MCPOnly is whether r wrote the agents' MCP files alone (changeMCP).
func (r *Result) MCPOnly() bool { return r != nil && r.mcpOnly }

// mcpProblem is whether p is one a sync of the MCP files alone finds
// again, or finds gone: the rest stand as the last whole sync found them.
func mcpProblem(p Problem) bool {
	return p.What == "mcp" || p.What == "wsl" || strings.HasPrefix(p.What, "mcp:") || strings.HasPrefix(p.What, "project:")
}

// Standing is the problems that stand after r, of those that stood
// before it (was): r's own, and when r wrote the MCP files alone, the
// others' too, which it didn't look at again.
func (r *Result) Standing(was []Problem) []Problem {
	if !r.MCPOnly() {
		return r.Problems
	}
	out := []Problem{}
	for _, p := range was {
		if !mcpProblem(p) {
			out = append(out, p)
		}
	}
	return append(out, r.Problems...)
}

// syncSteps are what a sync does, one agent's part at a time, in order. The
// agents gone from here that still have what magpie gave them (held) only
// have what was unticked taken out, after the rest.
func syncSteps(all, gone []*Target, b *backups, res *Result) []func(*Library) {
	// a skill whose app moved it is followed first, for every agent to
	// get the moved one (skill_moved.go)
	// an edit made in a subagent's own file too (subagent_file.go)
	// clash is what the first step found, for the agents' own
	var clash map[string]string
	steps := []func(*Library){func(l *Library) {
		l.carryCovered(all) // a plugin's agent that is a client listed already (one_client.go)
		l.twinsWhole(all)   // agents reading one folder or file (twins.go)
		l.followMovedSkills()
		l.markDangling()
		l.dropRemovedByCLI()
		l.followSubagentFiles()
		l.putMainEdits(l.readMainEdits(all), b, res) // one in an agent's own instructions (instr_take.go)
		l.takeInstrEdits(all, b, res)                // one in a sub-rule's file (instr_edits.go)
		clash = l.subClash
	}}
	for _, t := range all {
		steps = append(steps, func(l *Library) {
			if claudeCode(t) {
				// a plugin Claude Code loads itself isn't given it again
				// (claude_native_overlap.go)
				defer l.claudeAside()()
			}
			// nor one magpie installed in its own plugins (plugin_native.go)
			defer l.nativeAside(t)()
			l.subClash = clash
			l.syncInstructions(t, all, b, res, true)
			l.cindyLeftovers(t, b, res)
			l.syncMCP(t, b, res)
			l.syncHooks(t, b, res)
			l.syncEnv(t, b, res)
			l.syncSubagents(t, b, res)
			l.syncCommands(t, b, res)
			l.syncRules(t, b, res)
		})
	}
	// an edit made in an agent's copy of a skill goes to the library first,
	// for the others to get rather than be undone (takeEdits); one in a
	// gone agent's copy too, before that copy is taken out
	steps = append(steps, func(l *Library) { l.takeEdits(append(slices.Clone(all), gone...), res) })
	// each only for what it still holds on disk (Target.left): a place
	// the uninstall took away is never made again to take nothing out
	for _, t := range gone {
		steps = append(steps, func(l *Library) {
			l.cindyLeftovers(t, b, res)
			if t.left.mcp {
				l.syncMCP(t, b, res)
			}
			if t.left.hooks {
				l.syncHooks(t, b, res)
			}
			if t.left.env {
				l.syncEnv(t, b, res)
			}
			switch {
			case !t.left.skills:
			case t.OMB != "":
				l.syncOMBSkills(t, res, all)
			default:
				l.syncSkills(t, res, all)
			}
		})
	}
	// ~/.agents/skills first: an agent that reads it too gets no second
	// link to what is there already
	shared := realDir(sharedSkillsDir())
	steps = append(steps, func(l *Library) { l.sweepShared(append(slices.Clone(all), gone...), res) })
	steps = append(steps, func(l *Library) { l.syncShared(all, res) })
	for _, first := range []bool{true, false} {
		for _, t := range all {
			switch {
			case t.Desktop != nil:
				if !first {
					steps = append(steps, func(l *Library) {
						defer l.nativeAside(t)()
						l.syncDesktopSkills(t, res)
					})
				}
			case t.OMB != "":
				// after Claude Code's and Codex's, whose folders its
				// entries name (ombFrom)
				if !first {
					steps = append(steps, func(l *Library) { l.syncOMBSkills(t, res, all) })
				}
			case (t.Skills != "" && realDir(t.Skills) == shared) == first:
				steps = append(steps, func(l *Library) {
					if claudeCode(t) {
						defer l.claudeAside()()
					}
					defer l.nativeAside(t)()
					l.syncSkills(t, res, all)
				})
			}
		}
	}
	// magpie's copies in a WSL distro no agent there is linked to any more
	steps = append(steps, func(l *Library) { l.sweepWSLStores(append(slices.Clone(all), gone...), res) })
	return append(steps, func(l *Library) { l.syncProjectsWith(res, all, true) }, func(l *Library) { l.writeSubagentFiles(); l.pruneWritten() })
}

// resyncs are the syncs resync started that haven't ended: a command
// waits them out before it ends (Settled), and a test before its folder
// and environment go, or one still writing into .config/magpie fails its
// TempDir's removal (#9117)
var resyncs sync.WaitGroup

// resyncFailed is what the last sync resync started couldn't do in the
// agents' own plugin systems, for Settled to say.
var (
	resyncMu     sync.Mutex
	resyncFailed []Problem
)

// resync syncs in the background, after what why names
func resync(why string) {
	resyncs.Add(1)
	go func() {
		defer resyncs.Done()
		res, err := Sync()
		var failed []Problem
		if err != nil {
			log.Printf("library: syncing after %s: %v", why, err)
			failed = []Problem{{Agent: "library", What: "sync", Error: err.Error()}}
		} else {
			for _, p := range Failed(res.Problems) {
				if p.What == "plugins" || strings.HasPrefix(p.What, "plugin:") {
					failed = append(failed, p)
				}
			}
		}
		resyncMu.Lock()
		resyncFailed = failed
		resyncMu.Unlock()
	}()
}

// Settled waits for the syncs a change left running, and says what they
// couldn't install in an agent's own plugin system or take out of it. A
// command that does its work and ends is to wait for it: ended before,
// `magpie library plugin rm` left the plugin in Claude Code's and Codex's
// plugins until the next sync, for the commands that take it out ran
// behind it and went with it (ylorn on Discord).
func Settled() []Problem {
	resyncs.Wait()
	resyncMu.Lock()
	defer resyncMu.Unlock()
	failed := resyncFailed
	resyncFailed = nil
	return failed
}

// KeyHereChanged gives what the Library wrote with the gateway's key the
// one it is now, once a key is asked of this computer's apps or no longer
// is (gateway.KeyHere): billion-context's recipe (RekeyBili), and every
// agent's servers through the gateway, the hub's entries and Codex's
// (Sync).
func KeyHereChanged() error {
	err := RekeyBili()
	if _, e := Sync(); e != nil {
		err = errors.Join(err, e)
	}
	return err
}

// Sync writes the library into the agents again: after an agent is
// installed, or a profile brings another library in. magpie does one at
// every start, and the Library page waits on the lock for each read and
// change: held for the whole sync, through every agent's skills, the
// first operations after opening magpie took seconds (#1624, Hipple).
// It lets go after each agent's part, for whatever waits to go first.
func Sync() (*Result, error) {
	// a plugin's tools, a server of their own (plugin_tools.go)
	if _, err := adoptPluginTools(); err != nil {
		log.Printf("library: giving plugin tools a server: %v", err)
	}
	res := &Result{Changed: []string{}, Problems: []Problem{}}
	b := newBackups()
	var all, gone []*Target
	// what the step before learnt of the skills (hashes, copies found
	// untouched), kept while nothing else held the lock between
	var memo *Library
	var heldAt uint64
	step := func(f func(*Library)) error {
		mu.Lock()
		defer mu.Unlock()
		l, err := load()
		if err != nil {
			return err
		}
		if memo != nil && mu.held == heldAt+1 {
			memo.cacheMu.Lock()
			hashes := memo.hashes
			memo.cacheMu.Unlock()
			l.cacheMu.Lock()
			l.hashes = hashes
			l.cacheMu.Unlock()
			l.untouched = memo.untouched
		}
		f(l)
		if err := l.save(); err != nil {
			return err
		}
		memo, heldAt = l, mu.held
		return nil
	}
	// the agents are found under the lock, as a change finds them
	var npxDirs map[string]bool
	if err := step(func(l *Library) { all = Targets(); gone = l.held(all); npxDirs = l.npxDirs() }); err != nil {
		return nil, err
	}
	// the plugins given whole to the agents with plugins of their own,
	// by their commands, without the lock; the steps after leave their
	// parts out there (plugin_native.go)
	syncNative(all, res)
	for _, f := range syncSteps(all, gone, b, res) {
		if err := step(f); err != nil {
			return nil, err
		}
	}
	res.Backup = b.dir
	if b.dir != "" {
		mu.Lock()
		pruneBackups()
		mu.Unlock()
	}
	if len(res.dropped) > 0 {
		ending(res.dropped)
	}
	npxPrune(npxDirs)
	runGiven(res.run)
	return res, nil
}

func (l *Library) syncMCP(t *Target, b *backups, res *Result) {
	if res.unreached(t) {
		return
	}
	if t.MCP == nil {
		return
	}
	l.syncDesktopManaged(t, b, res)
	id := t.Agent.ID
	base := gatewayOf(t)
	run := runsFor(t, base)
	if t.MCP.Format == fmtCodex && t.Agent != nil {
		runs.Lock()
		if runs.wired == nil {
			runs.wired = map[string]bool{}
		}
		runs.wired[id] = run
		runs.Unlock()
	}
	a := l.applied(id)
	// an agent given no server, with none of magpie's in it, isn't read:
	// a file of its that can't be read is nothing the library did
	if len(a.MCP) == 0 && len(a.ToolRules) == 0 && (t.Gone || !slices.ContainsFunc(l.MCP, func(s *Server) bool { return slices.Contains(s.Agents, id) && t.MCP.takes(s) })) {
		return
	}
	if agent.KeyIsSecret() {
		// one an older magpie, or the agent, wrote with the key in it as
		// anyone's to read
		for _, p := range t.MCP.files() {
			edit.KeepKeyed(p)
		}
	}
	how := toolsOffOf(t)
	toolsOff := map[string][]string{}  // what magpie's in each entry's list now
	startup := map[string]entryWrote{} // the timeouts magpie's in each entry now
	entries, err := t.MCP.entries()
	if err != nil {
		res.fail(id, "mcp", err)
		return
	}
	write := func(what string, f func() error) bool {
		for _, p := range t.MCP.files() {
			if err := b.keep(id, p); err != nil {
				res.fail(id, what, err)
				return false
			}
		}
		if err := f(); err != nil {
			res.fail(id, what, err)
			return false
		}
		res.changed(id)
		return true
	}
	// with the hub on, the agent is given magpie's one entry in place of
	// the servers behind it (mcp_hub.go); one that can't take it keeps
	// each server's own
	hub, _ := l.hubFor(t, a, entries)
	if t.Gone {
		// nor is a gone agent given the hub anew
		hub = nil
		if l.MCPHub && slices.Contains(a.MCP, HubEntry) && l.server(HubEntry) == nil &&
			slices.ContainsFunc(l.MCP, func(s *Server) bool { return slices.Contains(s.Agents, id) && inHub(s, id) }) {
			hub = l.hubServerFor(t)
		}
	}
	hubbed := func(s *Server) bool { return hub != nil && inHub(s, id) }
	if t.MCP.Format == fmtCodex {
		hubForms.Lock()
		if hub != nil && !t.Gone {
			hubForms.m[t.MCP.Path] = hubForm{t: t, base: strings.TrimRight(gatewayOf(t), "/"), bridged: hub.Command != ""}
		} else {
			delete(hubForms.m, t.MCP.Path)
		}
		hubForms.Unlock()
	}
	var mine []string
	for _, name := range a.MCP {
		if s := l.server(name); s != nil && slices.Contains(s.Agents, id) && t.MCP.supports(s) == nil && t.MCP.takes(s) && !hubbed(s) {
			continue
		}
		if name == HubEntry && hub != nil {
			continue
		}
		e, ok := entries[name]
		if !ok && !t.MCP.holds(name) {
			continue
		}
		if !write("mcp:"+name, func() error { return t.MCP.del(name) }) {
			mine = append(mine, name)
			toolsOff[name] = a.ToolsOff[name]
			startup[name] = wroteOf(a.Startup, a.Calls, a.Direct, name)
			continue
		}
		s, as := l.server(name), name
		if to := l.renamed[name]; s == nil && to != "" {
			s, as = l.server(to), to
		}
		if s == nil && name == HubEntry {
			s = l.hubServerFor(t)
		}
		a.keepOwn(t.MCP, s, as, e, wroteOf(a.Startup, a.Calls, a.Direct, name), a.ToolsOff[name])
		if had, ok := t.MCP.decode(name, e); ok && e != nil {
			res.dropped = append(res.dropped, had)
		}
	}
	// an entry of the agent's own under the name of a server the hub now
	// gives it would put that server's tools in front of the agent twice,
	// once whole beside the hub's (Col0urfu1_ on X: context went up with
	// the router on). With the router off magpie writes the Library's
	// server over that entry, so with it on the entry goes, kept in the
	// backup as then. One magpie wrote for another agent sharing the file
	// stays that agent's
	if hub != nil && !t.Gone {
		for _, s := range l.MCP {
			if !slices.Contains(s.Agents, id) || !hubbed(s) || s.Name == HubEntry || slices.Contains(a.MCP, s.Name) {
				continue
			}
			if e, ok := entries[s.Name]; !ok || t.MCP.foreign(e) != nil || l.sharerWrote(t, s.Name) {
				continue
			}
			if write("mcp:"+s.Name, func() error { return t.MCP.del(s.Name) }) {
				a.keepOwn(t.MCP, s, s.Name, entries[s.Name], entryWrote{}, nil)
			}
		}
	}
	given := []*Server{}
	for _, s := range l.MCP {
		if slices.Contains(s.Agents, id) && !hubbed(s) && t.MCP.takes(s) {
			given = append(given, s)
		}
	}
	if !t.Gone && slices.ContainsFunc(given, givesSecret) {
		for _, p := range t.MCP.files() {
			edit.HoldsSecret(p)
		}
	}
	if hub != nil {
		given = append(given, hub)
	}
	for _, s := range given {
		// an agent gone from here is given nothing: what it has still
		// stays its, until unticked
		if t.Gone {
			if slices.Contains(a.MCP, s.Name) {
				mine = append(mine, s.Name)
				toolsOff[s.Name] = a.ToolsOff[s.Name]
				startup[s.Name] = wroteOf(a.Startup, a.Calls, a.Direct, s.Name)
			}
			continue
		}
		isHub := s == hub
		if !isHub {
			s = through(s, base)
		}
		if err := t.MCP.supports(s); err != nil {
			res.cant(id, "mcp:"+s.Name, err)
			continue
		}
		// before side, which names its variables for WSL; an app's own
		// server (ChatGPT's node_repl) stays as its app writes it
		if !appOwned(s, t.Agent) {
			s = noTrack(s)
		}
		s, _ = t.MCP.side(s)
		if !t.MCP.WSL {
			s = npxDirect(s)
		}
		s = forSerena(s, id)
		// a server the user keeps direct is started by Codex itself, in
		// the thread's folder (#4382): magpie would start it from home
		if run && s.Hub != HubDirect && !isHub {
			if via, spec, ok := runVia(s, base); ok {
				if res.run == nil {
					res.run = map[string]runSpec{}
				}
				s, res.run[s.Name] = via, spec
			}
		}
		s = t.MCP.withCmdVars(s)
		s = withWrote(s, wroteOf(a.Startup, a.Calls, a.Direct, s.Name))
		old := entries[s.Name]
		if err := t.MCP.foreign(old); err != nil {
			res.fail(id, "mcp:"+s.Name, err)
			continue
		}
		// one written there anew gets back what its user had added to it
		// before it was taken out
		from := old
		if from == nil {
			from = ownBack(a.Own[s.Name])
		}
		// the tools turned off, in the list its entry has of them
		var off *toolsEdit
		prev := a.ToolsOff[s.Name]
		if isHub && t.MCP.Format == fmtCodex && old != nil && !hubShaped(old) {
			// the router's entry in Codex as the user made it, neither its
			// address nor `magpie mcp hub` (hubBridged): theirs, never
			// written over, while magpie still has it down as its own
			mine = append(mine, s.Name)
			toolsOff[s.Name] = prev
			startup[s.Name] = wroteOf(a.Startup, a.Calls, a.Direct, s.Name)
			continue
		}
		offMine := prev
		if how == toolsInEntry {
			e, m, err := entryToolsEdit(t.MCP, from, prev, s.DisabledTools)
			if err != nil {
				res.fail(id, "mcp:"+s.Name, err)
			}
			off, offMine = e, m
		}
		if old != nil && off == nil {
			if cur, ok := t.MCP.current(s.Name, old, s); ok && cur.same(s) && t.MCP.has(s) && !t.MCP.behind(s, old) {
				mine = append(mine, s.Name)
				toolsOff[s.Name] = offMine
				startup[s.Name] = t.MCP.written(s, old)
				continue
			}
		}
		if write("mcp:"+s.Name, func() error { return t.MCP.putEntry(s, off.apply(t.MCP.merged(s, from))) }) {
			mine = append(mine, s.Name)
			toolsOff[s.Name] = offMine
			startup[s.Name] = t.MCP.written(s, from)
		} else if old != nil {
			toolsOff[s.Name] = prev // the entry is as it was
			startup[s.Name] = wroteOf(a.Startup, a.Calls, a.Direct, s.Name)
		}
	}
	a.MCP = mine
	a.dropOwn(l, mine)
	for k := range startup {
		if !slices.Contains(mine, k) {
			delete(startup, k)
		}
	}
	a.Startup, a.Calls, a.Direct = splitWrote(startup)
	for k, v := range toolsOff {
		if len(v) == 0 {
			delete(toolsOff, k)
		}
	}
	a.ToolsOff = toolsOff
	if len(a.ToolsOff) == 0 {
		a.ToolsOff = nil
	}
	if how == toolsClaudeDeny || how == toolsOpenCode {
		l.syncToolRules(t, how, mine, b, res)
	}
}

// ---- the page -------------------------------------------------------------

// AgentView is an agent as the page lists it, with where it keeps each.
type AgentView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Icon         string `json:"icon"`
	Instructions string `json:"instructions,omitempty"`
	MCP          string `json:"mcp,omitempty"`
	Skills       string `json:"skills,omitempty"`
	// ProjectSkills is the folder in a project it reads skills from
	ProjectSkills string `json:"projectSkills,omitempty"`
	// ProjectMCP is the file, in a project, it reads MCP servers from
	ProjectMCP string `json:"projectMCP,omitempty"`
	// ProjectSubagents is the folder in a project it reads subagents from
	ProjectSubagents string `json:"projectSubagents,omitempty"`
	// ProjectHooks is the file in a project it reads hooks from, which a
	// project's plugins' hooks are written into (project_plugins.go)
	ProjectHooks string `json:"projectHooks,omitempty"`
	// ProjectInstructions is the file in a project it reads the
	// project's instructions from, when there is none yet
	ProjectInstructions string `json:"projectInstructions,omitempty"`
	// ProjectNoSSE: its project file can't take a server over SSE
	ProjectNoSSE bool `json:"projectNoSSE,omitempty"`
	// ProjectOff and ProjectSkillOff: a server, or a skill, it has from
	// the Library can be turned off for it in one project (project_scope.go)
	ProjectOff      bool     `json:"projectOff,omitempty"`
	ProjectSkillOff bool     `json:"projectSkillOff,omitempty"`
	SkillsAlso      []string `json:"skillsAlso,omitempty"`
	// SameSkills and SameMCP are its twins (twins.go): the agents reading
	// its very skills folder, or MCP file, which the page shows with it as
	// one choice
	SameSkills []string `json:"sameSkills,omitempty"`
	SameMCP    []string `json:"sameMCP,omitempty"`
	// Covers are the agents plugins add that are this very client
	// (one_client.go), which the page lists no more: one of them hidden
	// on the Agents page hides this one
	Covers []string `json:"covers,omitempty"`
	// SharedBy are the detected host agents that read this agent's shared
	// folder when the agent itself isn't installed (#10798): hiding every
	// one of them on the Agents page hides this entry in the Library too
	SharedBy []string `json:"sharedBy,omitempty"`
	Note     string   `json:"note,omitempty"`
	NoSSE    bool     `json:"noSSE,omitempty"`
	NoRemote bool     `json:"noRemote,omitempty"`
	// CommandsOnly: it runs only a server it starts as a command, and
	// keeps every remote one in a store of its own that magpie doesn't
	// write (Claude Science, science.go)
	CommandsOnly bool `json:"commandsOnly,omitempty"`
	// NoEnvRefs: it reads no ${NAME} from its MCP config, so a server
	// whose headers or environment have one isn't given to it (envref.go)
	NoEnvRefs bool `json:"noEnvRefs,omitempty"`
	// ToolsOff: it can be told to leave out single tools of a server
	// (mcp_tools_off.go); the page names those that can't
	ToolsOff bool `json:"toolsOff,omitempty"`
	// Startup: it is given a server's independent startup timeout
	// (mcpFile.startupKey), not a shared request/tool timeout
	Startup bool   `json:"startup,omitempty"`
	MCPVia  string `json:"mcpVia,omitempty"`
	// Hub, with the MCP hub on, is "on" for an agent given magpie's one
	// entry in place of its servers, or why it keeps theirs: no-remote
	// (it reaches no server over HTTP), taken (a library server is called
	// magpie), own (it has an entry called magpie of its own) or unreadable
	// (its MCP file could not be read), told before the first of the hub's
	// servers is ticked for it too; "" for one given none of them that
	// could take the entry
	Hub string `json:"hub,omitempty"`
	// SkillRouter, with the skill router on, is "on" for an agent whose
	// skills folder is given the router's skill, or why it keeps each skill's
	// own link (routerWhy): copies, liveagent, shared, taken or own; or
	// "none" for an agent whose folder takes it and has no skill to list
	SkillRouter string `json:"skillRouter,omitempty"`
	// RouterUnnamed, for an agent given the router, is how many of the
	// skills it lists the description in the agent's prompt doesn't name
	RouterUnnamed int `json:"routerUnnamed,omitempty"`
	// How is the way it is given its skills, link or copy, and HowOwn its
	// own over the library's; MustCopy is one that can only take copies
	// (in WSL, Claude Desktop, LiveAgent). CopyWhy is why it gets copies
	// without asking for them (copyWhy): desktop, liveagent, wsl,
	// junction, or shared with CopyWith, the agents given copies that read
	// the very same folder
	How      string   `json:"how,omitempty"`
	HowOwn   bool     `json:"howOwn,omitempty"`
	MustCopy bool     `json:"mustCopy,omitempty"`
	CopyWhy  string   `json:"copyWhy,omitempty"`
	CopyWith []string `json:"copyWith,omitempty"`
	// AccountSkills, for Claude Desktop, is that it was signed in to a
	// claude.ai account where magpie gives it skills, and not on a gateway
	// (its 3p mode) anywhere: Desktop's Skills settings then list only the
	// account's skills, never a local one (desktopListsLocal)
	AccountSkills bool `json:"accountSkills,omitempty"`
	// Gone: not installed here any more, and listed only for what magpie
	// gave it to be taken out (held); it is given nothing new
	Gone bool `json:"gone,omitempty"`
	// Holds, for a Gone agent, are the kinds of what magpie gave it that
	// are still on disk ("skills", "mcp", "hooks", "env"): the rows of
	// those list it, and no other (withGone in client.js)
	Holds []string `json:"holds,omitempty"`
	// Remote: not on this computer, and connected to the MCP router at its
	// own address from another one (remote_agents.go): it is given the
	// router's servers alone, and magpie writes nothing for it
	Remote bool `json:"remote,omitempty"`
	// Asleep is the WSL distro, not running now, the agent is in: it is
	// listed by what magpie last knew of it (wsl_asleep.go), and a change
	// for it is written there when the distro next runs. Unseen: magpie
	// never saw where it keeps its MCP servers or skills, so its ticks
	// can't be shown or changed until the distro runs
	Asleep string `json:"asleep,omitempty"`
	Unseen bool   `json:"unseen,omitempty"`
	// PickOnly: it is given only what the user picks it for, so nothing new
	// starts ticked for it (pickOnly)
	PickOnly bool `json:"pickOnly,omitempty"`
	// Elsewhere are the other computers syncing this library that the
	// agent is on, not being on this one (elsewhere.go): it is listed by
	// what its computer told of it, and what is ticked for it is given it
	// there, at that computer's next sync; nothing is written here
	Elsewhere []string `json:"elsewhere,omitempty"`
}

// ServerView is a library server, and what each agent it's on made of it.
type ServerView struct {
	*Server
	Icon string `json:"icon,omitempty"`
	// Problems are the agents it couldn't be given to, and why
	Problems map[string]string `json:"problems,omitempty"`
	// SignIn is magpie's sign-in to a streamable HTTP server, which the
	// agents then use (#615)
	SignIn *mcpauth.Status `json:"signIn,omitempty"`
	// Dead are its tools, one of magpie's own, that can only say how to
	// set them up while a Remote magpie's router is in the Library: the
	// router gives its copy of them (deadOwn), and its row says so
	Dead []string `json:"dead,omitempty"`
	// Past are the agents given it that reach it with no magpie between
	// them: its tools' defaults aren't filled in for those (reachesItself)
	Past []string `json:"past,omitempty"`
}

// SkillView is a library skill as the page shows it.
type SkillView struct {
	Name             string            `json:"name"`
	Bundle           string            `json:"bundle,omitempty"` // the plugin it came with
	Description      string            `json:"description"`
	FrontmatterError string            `json:"frontmatterError,omitempty"`
	Source           string            `json:"source,omitempty"`
	Kind             string            `json:"kind"`             // github, git, folder, or "" for one kept in the library
	Origin           string            `json:"origin,omitempty"` // on GitHub, as CC Switch installed it: it can be updated from there
	Repo             string            `json:"repo,omitempty"`   // the repository it came from, however it came in, for the page to group by
	Icon             string            `json:"icon,omitempty"`
	Agents           []string          `json:"agents"`
	Missing          bool              `json:"missing,omitempty"` // its folder is gone
	Problems         map[string]string `json:"problems,omitempty"`
	Check            *SkillCheck       `json:"check,omitempty"` // what the last check for updates found
	// Always are the agents that have it whatever the library gives them:
	// it is kept in ~/.agents/skills, which they read themselves (#595)
	Always []string `json:"always,omitempty"`
	// Shared is its entry in ~/.agents/skills when it is kept there:
	// HandOverSkills moves it into the library's own folder
	Shared string `json:"shared,omitempty"`
	// SharedElsewhere: that entry only links to a folder kept elsewhere,
	// which stays there when it's handed over; only the link goes
	SharedElsewhere bool `json:"sharedElsewhere,omitempty"`
	// Behind are the agents given it as a copy whose copy differs from it,
	// till the next sync makes it again
	Behind []string `json:"behind,omitempty"`
	// Edited is set for one from GitHub changed here since it was fetched,
	// in the library or in an agent's copy: an update replaces that, so
	// the page asks first (#1449)
	Edited bool `json:"edited,omitempty"`
	// Pending is one a sync brought by its source and not yet fetched
	// from there on this computer (Skill.Pending): Update tries again
	Pending bool `json:"pending,omitempty"`
	// Gone is when its source was found without it: removed there, the
	// page offers to take it out (skill_gone.go)
	Gone string `json:"gone,omitempty"`
	// OffHere is set when it is turned off on this computer alone: Agents
	// are still the ones a sync carries to the others
	OffHere bool `json:"offHere,omitempty"`
	// Note is the user's own note on it (Skill.Note)
	Note string `json:"note,omitempty"`
	// Manual: its SKILL.md sets disable-model-invocation (meta.Manual)
	Manual bool `json:"manual,omitempty"`
	// Router is "direct" for one the skill router leaves out (Skill.Router)
	Router string `json:"router,omitempty"`
	// Back are the agents it was brought in from: Remove gives it back
	// to them as they had it (Skill.Home)
	Back []string `json:"back,omitempty"`
	// Calls are skills of its repository it calls that the library
	// doesn't have, or doesn't give the agents it goes to (skill_calls.go)
	Calls []CallView `json:"calls,omitempty"`
}

// View is the Library page.
type View struct {
	Agents  []AgentView  `json:"agents"`
	Servers []ServerView `json:"servers"`
	// Hooks are the library's hooks, and HookAgents what each agent on
	// this computer can take of them (hooks.go)
	Hooks      []HookView      `json:"hooks"`
	HookAgents []HookAgentView `json:"hookAgents"`
	// Env are the library's variables, and EnvAgents what each agent on
	// this computer can take of them (env.go)
	Env       []EnvView      `json:"env"`
	EnvAgents []EnvAgentView `json:"envAgents"`
	// Subagents are the library's subagents, and SubagentAgents what
	// each agent on this computer makes of them (subagents.go)
	Subagents      []SubagentView      `json:"subagents"`
	SubagentAgents []SubagentAgentView `json:"subagentAgents"`
	// Commands are the library's slash commands, and CommandAgents what
	// the agents that can take them do with them
	Commands      []CommandView      `json:"commands"`
	CommandAgents []CommandAgentView `json:"commandAgents"`
	// Rules are the library's rules, and RuleAgents what the agents that
	// can take them do with them (rules.go)
	Rules        []RuleView      `json:"rules"`
	RuleAgents   []RuleAgentView `json:"ruleAgents"`
	FoundServers []Found         `json:"foundServers"`
	// FoundHooks are the hooks the agents run that magpie didn't give
	// them (hooks_found.go)
	FoundHooks []FoundHook `json:"foundHooks"`
	// Plugins are the plugins kept as one item each (plugin.go)
	Plugins     []PluginView `json:"plugins"`
	Skills      []SkillView  `json:"skills"`
	FoundSkills []FoundSkill `json:"foundSkills"`
	// SameNameSkills are the agents' own skills by a name the library
	// has a skill of too, which FoundSkills leaves out (skill_samename.go)
	SameNameSkills []SameNameSkill `json:"sameNameSkills,omitempty"`
	// NewFoundSkills are the names of those the page offers to take over
	// in one click, and TakeOverDirect whether each is kept out of the
	// skill router then; each stays with the agents that had it
	// (skill_takeover.go)
	NewFoundSkills []string `json:"newFoundSkills,omitempty"`
	// FoundSkip are the agents left out of FoundSkills (Library.FoundSkip)
	FoundSkip      []string `json:"foundSkip,omitempty"`
	TakeOverDirect bool     `json:"takeOverDirect,omitempty"`
	// NewSkills are skills a check found its skills' repositories, or
	// the folders they were added from, to have beside them since, to
	// add or set aside
	NewSkills []NewSkill `json:"newSkills"`
	// CheckFolders is whether a check looks in folders the user added
	// skills from, which the page then offers with no remote skill
	CheckFolders bool          `json:"checkFolders,omitempty"`
	Projects     []ProjectView `json:"projects"`
	// ClaudeInstalled are the plugins Claude Code has installed itself,
	// which a project can turn on for its folder (project_claude_plugins.go)
	ClaudeInstalled []ClaudePluginView `json:"claudeInstalled"`
	Instructions    *InstructionsView  `json:"instructions"`
	Dir             string             `json:"dir"`
	Backups         string             `json:"backups"`
	SkillGroups     []SkillGroup       `json:"skillGroups"`
	CopySkills      bool               `json:"copySkills"` // the library gives skills as copies (#896)
	// SharedSkills: every skill on here is in ~/.agents/skills too
	// (skills_shared.go), at SharedDir
	SharedSkills bool   `json:"sharedSkills"`
	SharedDir    string `json:"sharedDir"`
	// AutoUpdateSkills: the skills from GitHub and git repositories are
	// updated by themselves (skill_autoupdate.go)
	AutoUpdateSkills bool `json:"autoUpdateSkills"`
	// SkillOwnWay: how an agent's own skill by a library skill's name is
	// settled, "" until the user chooses (skill_ownway.go)
	SkillOwnWay string `json:"skillOwnWay"`
	// MCPHub: the agents are given magpie's one MCP server in place of
	// the library's (#2679), at HubPath<agent> on the gateway
	MCPHub  bool   `json:"mcpHub"`
	HubPath string `json:"hubPath"`
	// SkillRouter: the agents are given magpie's one skill, magpie-skills,
	// listing their skills in place of a link of each (skill_router.go).
	// SkillRouterName is that skill's name, and SkillRouterNamed whether
	// the user gave it that name in place of magpie-skills
	SkillRouter      bool   `json:"skillRouter"`
	SkillRouterName  string `json:"skillRouterName"`
	SkillRouterNamed bool   `json:"skillRouterNamed"`
	// HubNote is what the router says of itself to the agents (settings'
	// RouterNote), and HubName what it says with none: this computer's
	// name, to an agent on another computer (gateway.hubWhere)
	HubNote string `json:"hubNote"`
	HubName string `json:"hubName"`
	// HubAllTools: every agent is given the router's tools whole, none on
	// demand (settings' RouterAllTools, gateway.hubOnDemand)
	HubAllTools bool `json:"hubAllTools"`
	// HubCode: the router gives every agent run_code beside its tools
	// (settings' RouterNoCode, gateway.hubCodeOn)
	HubCode bool `json:"hubCode"`
	// MCPNoTrack: the servers are given their telemetry opt-outs
	// (settings' MCPTelemetry, noTrack)
	MCPNoTrack bool `json:"mcpNoTrack"`
	// HubFindsItself names the agents given every tool whole, as they
	// search their tools themselves, and HubOnDemandOver how many tools an
	// agent is given whole at most (gateway.HubFindsItself,
	// gateway.HubOnDemandOver): the Tools on demand row says them
	HubFindsItself  []string `json:"hubFindsItself"`
	HubOnDemandOver int      `json:"hubOnDemandOver"`
	// HubOnDemandQuery is the query the address for other apps takes to
	// give its tools on demand (gateway.HubOnDemandQuery): Connect's
	// Other apps tab gives that address too
	HubOnDemandQuery string `json:"hubOnDemandQuery"`
	// CheckDue is set when the skills from GitHub weren't checked for
	// updates since magpie started, or not for a while: the page checks
	// them as it shows them (#1449)
	CheckDue bool `json:"checkDue,omitempty"`
	// PluginCheckDue is CheckDue for the Claude plugins (plugin_check.go)
	PluginCheckDue bool `json:"pluginCheckDue,omitempty"`
	// IconsDue is set while a server's website is being asked for its icon
	// (AskIcons): the page reads itself again to show it
	IconsDue bool `json:"iconsDue,omitempty"`
	// iconHosts are the hosts whose websites' icons the servers show, or
	// would (siteHost)
	iconHosts []string
	// Partial is a glance (Glance): FoundSkills and each skill's Behind
	// aren't read yet
	Partial bool `json:"partial,omitempty"`
}

// Read is the whole page: the library, and what's found in the agents.
// problems are those of the last change, for the page to keep showing.
func Read(problems []Problem) (*View, error) { return readView(problems, readWhole) }

// Glance is the page but for what takes reading the agents' skill folders
// through: the skills the agents have of their own, and which copies are
// out of date (Partial). The page shows it at once, and Read's after it
// (0day404, #541): on a machine with many big skills in many agents, that
// part can take minutes the first time.
func Glance(problems []Problem) (*View, error) { return readView(problems, readGlance) }

// ReadMCP is the page's part a change to the MCP servers alone
// (changeMCP) can change: the agents, the servers, those found in the
// agents, and the projects. Nothing of the skills is read, which on
// Windows was seconds of the answer to each such change (zysicyj on X);
// the page keeps the rest it has.
func ReadMCP(problems []Problem) (*View, error) { return readView(problems, readMCP) }

// readKind is how much of the page readView reads.
type readKind int

const (
	readWhole  readKind = iota
	readGlance          // Glance
	readMCP             // ReadMCP
)

func readView(problems []Problem, kind readKind) (*View, error) {
	glance := kind != readWhole
	mu.Lock()
	locked := true
	forget := func() {}
	defer func() {
		if locked {
			forget()
			mu.Unlock()
		}
	}()
	l, err := load()
	if err != nil {
		return nil, err
	}
	// each folder on the way to a path is looked at once while the lock
	// is held (linkmemo.go, #1771)
	forget = readParts()
	// a skill whose app moved it to its new version's folder is linked
	// there (skill_moved.go); what was kept of the links is let go then,
	// for the rest of the read to see the new one. Not for the answer to a
	// change to the servers, which reads no skill: the next read does both
	moved := kind != readMCP && l.followMovedSkills()
	dangling := kind != readMCP && l.markDangling()
	// one `npx skills remove` took away goes from the library on its own
	// (skill_dangling.go, #7226), and the agents' links to it with a sync
	dropped := kind != readMCP && l.dropRemovedByCLI()
	if dangling || moved || dropped {
		forget()
		forget = readParts()
		if err := l.save(); err != nil {
			return nil, err
		}
	}
	if dropped {
		forget()
		forget = func() {}
		res := l.sync()
		if err := l.save(); err != nil {
			return nil, err
		}
		problems = append(slices.Clone(problems), res.Problems...)
		forget = readParts()
	}
	// a skill that went in beside itself before magpie told the two
	// apart (skill_beside.go) is folded back on the next read, not only on
	// the next change: upgrading alone left blog-team beside blog (Refeccd
	// on X). The agents' links follow at once, as after a change: a
	// folded copy's folder is gone, and theirs would point at nothing.
	if slices.ContainsFunc(l.Skills, func(s *Skill) bool { return s.Called != "" && s.Source.remote() }) {
		if folded := l.foldBeside(); len(folded) > 0 {
			forget()
			forget = func() {}
			if err := l.save(); err != nil {
				return nil, err
			}
			res := l.sync()
			if err := l.save(); err != nil {
				return nil, err
			}
			problems = append(slices.Clone(problems), res.Problems...)
			forget = readParts()
		}
	}
	// a skill folder copied into the library's own by hand is listed
	// (skill_adopt.go, jwaitq on Discord). Not on a glance: bringing one
	// in reads the agents' skill folders through, which a glance never
	// waits on (#541); the read after it brings it in
	if !glance {
		if adopted, given := l.adoptLibraryFolders(); len(adopted) > 0 {
			forget()
			forget = func() {}
			if err := l.save(); err != nil {
				return nil, err
			}
			if given {
				res := l.sync()
				if err := l.save(); err != nil {
					return nil, err
				}
				problems = append(slices.Clone(problems), res.Problems...)
			}
			forget = readParts()
		}
	}
	// a plugin's tools, a server of their own (plugin_tools.go), and a
	// Remote magpie's router (bridge_mcp.go): saved, and given to the
	// agents by a sync of their own
	if plugins, bridges := l.adoptPlugins(), l.adoptBridges(); plugins || bridges {
		if err := l.save(); err != nil {
			return nil, err
		}
		resync("plugin tools")
	}
	// the agents are found once for the whole read: finding them looks
	// through every agent's folders, in WSL too (#1624)
	targets, asleep := targetsAsleep(false)
	v := &View{Agents: []AgentView{}, Servers: []ServerView{}, Skills: []SkillView{}, FoundSkills: []FoundSkill{}, Dir: Dir(), Backups: BackupDir(), CopySkills: l.CopySkills, SharedSkills: l.SharedSkills, SharedDir: sharedSkillsDir(), AutoUpdateSkills: l.AutoUpdateSkills, SkillOwnWay: l.SkillOwnWay, FoundSkip: l.FoundSkip, MCPHub: l.MCPHub, SkillRouter: l.SkillRouter, SkillRouterName: l.routerName(), SkillRouterNamed: l.SkillRouterName != "", HubPath: gateway.HubMCPPath, HubNote: settings.Shared().RouterNote, HubName: gateway.HostName(), HubAllTools: settings.Shared().RouterAllTools, HubCode: !settings.Shared().RouterNoCode, MCPNoTrack: !settings.Shared().MCPTelemetry, HubFindsItself: hubFindsItself(), HubOnDemandOver: gateway.HubOnDemandOver, HubOnDemandQuery: gateway.HubOnDemandQuery, Partial: kind == readGlance}
	if kind != readMCP {
		v.Instructions = l.instructionsView(targets, asleep)
	}
	// each agent's skills folder as it really is, links followed: the
	// agents reading the same one get copies together (copyWhy)
	skillsAt := map[*Target]string{}
	for _, t := range targets {
		if t.Skills != "" {
			skillsAt[t] = realDir(t.Skills)
		}
	}
	for _, t := range targets {
		av := AgentView{ID: t.Agent.ID, Name: t.Agent.Name, Icon: t.Agent.Icon, Instructions: t.Instructions, Skills: t.Skills,
			SkillsAlso: t.SkillsAlso, SameSkills: t.SameSkills, SameMCP: t.SameMCP, Covers: t.Covers, SharedBy: t.SharedBy, Note: t.Note, MCPVia: t.MCPVia, ProjectSkills: ProjectSkillsDir(t.Agent.ID), ProjectMCP: ProjectMCPFile(t.Agent.ID), ProjectSubagents: ProjectSubagentsDir(t.Agent.ID), ProjectHooks: ProjectHooksFile(t.Agent.ID),
			ProjectInstructions: ProjectInstrFile(t.Agent.ID),
			ProjectOff:          slices.Contains(projectOffAgents, t.Agent.ID), ProjectSkillOff: slices.Contains(projectSkillOffAgents, t.Agent.ID),
			ProjectNoSSE: ProjectNoSSE(t.Agent.ID)}
		if t.Skills != "" {
			_, av.HowOwn = l.SkillHow[t.Agent.ID]
			av.How, av.MustCopy = l.howOf(t.Agent.ID), t.Copy || t.Desktop != nil
			var sharers []*Target
			for _, o := range targets {
				if o != t && o.Skills != "" && skillsAt[o] == skillsAt[t] {
					sharers = append(sharers, o)
				}
			}
			av.CopyWhy, av.CopyWith = l.copyWhy(t, sharers)
			// its folder is ~/.agents/skills, which an agent that can't
			// use a link reads too: copies there (sharedCopies)
			if av.CopyWhy == "" && !av.MustCopy && av.How != HowCopy && skillsAt[t] == realDir(sharedSkillsDir()) && sharedCopies(targets) {
				for _, o := range targets {
					if o != t && !o.Gone && o.Agent.WSL == "" && o.readsSharedDir() && slices.Contains(linkBlind, baseID(o)) {
						av.CopyWith = append(av.CopyWith, o.Agent.Name)
					}
				}
				av.CopyWhy = copyShared
			}
			av.AccountSkills = len(t.Desktop) > 0 && !slices.ContainsFunc(t.Desktop, desktopListsLocal)
			if av.MustCopy || av.CopyWhy == copyShared {
				av.How = HowCopy
			}
			if l.SkillRouter {
				av.SkillRouter = "on"
				if why := l.routerWhy(t, av.How == HowCopy); why != "" {
					av.SkillRouter = why
				} else if a := l.Applied[t.Agent.ID]; !t.Gone && (a == nil || !a.Router) {
					// the folder takes it, yet no skill is listed there:
					// none is ticked for the agent, or each is kept direct
					av.SkillRouter = routerNone
				} else if a != nil {
					av.RouterUnnamed = a.RouterUnnamed
				}
			}
		}
		if t.MCP != nil {
			av.MCP = t.MCP.Path
			av.NoSSE = t.MCP.supports(&Server{Transport: "sse"}) != nil
			av.NoRemote = t.MCP.supports(&Server{Transport: "http"}) != nil
			av.CommandsOnly = t.MCP.Format == fmtScience
			av.NoEnvRefs = t.MCP.refsOf() == envSyntax{}
			av.ToolsOff = toolsOffOf(t) != toolsNone
			av.Startup = t.MCP.startupKey() != ""
			if l.MCPHub {
				a := l.Applied[t.Agent.ID]
				if a == nil {
					a = &Applied{}
				}
				if entries, err := t.MCP.entries(); err == nil {
					if hs, why := l.hubFor(t, a, entries); hs != nil {
						av.Hub = "on"
					} else if why != "" {
						av.Hub = why
					} else if slices.ContainsFunc(l.MCP, func(s *Server) bool { return inHub(s, t.Agent.ID) }) {
						// before the first server is ticked for it, what would keep
						// it off the router, so its chips agree with reach.takes
						av.Hub = l.hubWhy(t, a, entries, l.hubServerFor(t))
					}
				} else {
					av.Hub = hubUnreadable
				}
			}
		}
		v.Agents = append(v.Agents, av)
	}
	// an agent gone from here that still has what magpie gave it: listed on
	// the rows of what it has, for that to be taken out (held)
	gone := l.held(targets)
	// Skills and MCP only for a kind it still holds, the rows of which
	// list it (withGone in client.js)
	for _, t := range gone {
		av := AgentView{ID: t.Agent.ID, Name: t.Agent.Name, Icon: t.Agent.Icon, Gone: true}
		if t.left.skills {
			av.Skills = t.Skills
		}
		if t.MCP != nil && t.left.mcp {
			av.MCP = t.MCP.Path
		}
		av.Holds = t.left.names()
		v.Agents = append(v.Agents, av)
	}
	// a stopped WSL distro's agents, by what magpie last knew of them:
	// nothing of theirs is opened, which would start the distro (#3896)
	for _, a := range asleep {
		if av, ok := l.asleepView(a); ok {
			v.Agents = append(v.Agents, av)
		}
	}
	// an agent on another computer using the router (remote_agents.go)
	v.Agents = append(v.Agents, l.remoteViews(v.Agents)...)
	// an agent on another computer syncing this library (elsewhere.go)
	v.Agents = append(v.Agents, l.elsewhereViews(v.Agents)...)
	for i := range v.Agents {
		v.Agents[i].PickOnly = pickOnly(v.Agents[i].ID)
	}
	of := func(what string) map[string]string {
		m := map[string]string{}
		for _, p := range problems {
			if p.What == what {
				m[p.Agent] = p.Error
			}
		}
		if len(m) == 0 {
			return nil
		}
		return m
	}
	bridged := slices.ContainsFunc(l.MCP, func(s *Server) bool { return s.Bridge != "" })
	onHub := map[string]bool{}
	for _, a := range v.Agents {
		onHub[a.ID] = l.MCPHub && a.Hub == "on"
	}
	for _, s := range l.MCP {
		// one on no agent yet has none, not null, for the page to look in
		if s.Agents == nil {
			c := *s
			c.Agents = []string{}
			s = &c
		}
		sv := ServerView{Server: s, Icon: v.iconOf(l, s), Problems: of("mcp:" + s.Name)}
		if r := ownRoute(s); bridged && r != "" {
			sv.Dead = gateway.OwnDeadTools(r)
		}
		if s.Transport == "http" {
			st := mcpauth.StatusOf(s.Name, s.URL)
			sv.SignIn = &st
		}
		for _, t := range targets {
			if t.MCP != nil && slices.Contains(s.Agents, t.Agent.ID) {
				if err := t.MCP.supports(s); err != nil {
					if sv.Problems == nil {
						sv.Problems = map[string]string{}
					}
					sv.Problems[t.Agent.ID] = err.Error()
				}
				if reachesItself(s, t, onHub[t.Agent.ID], sv.SignIn != nil && sv.SignIn.SignedIn) {
					sv.Past = append(sv.Past, t.Agent.ID)
				}
			}
		}
		v.Servers = append(v.Servers, sv)
	}
	if kind == readMCP {
		v.FoundServers = foundServersOf(l, targets)
		for i := range v.FoundServers {
			v.FoundServers[i].Icon = v.iconOf(l, v.FoundServers[i].Server)
		}
		v.Projects = projectViews(l, problems)
		v.Plugins = l.pluginsView()
		return v, nil
	}
	v.Hooks, v.HookAgents = l.hooksView(append(slices.Clone(targets), gone...), asleep, of)
	v.Env, v.EnvAgents = l.envView(append(slices.Clone(targets), gone...), of)
	v.Subagents, v.SubagentAgents = l.subagentsView(targets, asleep, of)
	v.Commands, v.CommandAgents = l.commandsView(targets, asleep, of)
	v.Rules, v.RuleAgents = l.rulesView(targets, asleep, of)
	v.Plugins = l.pluginsView()
	tr := &tracer{}
	for _, s := range l.Skills {
		sv := SkillView{Name: s.Name, Bundle: s.Bundle, Agents: append([]string{}, s.Agents...), Icon: skillIcon(s), Problems: of("skill:" + s.Name), Repo: tr.repoOf(s), OffHere: s.OffHere, Note: s.Note, Router: s.Router, Pending: s.Pending}
		if s.Source != nil {
			sv.Source, sv.Kind = s.Source.String(), s.Source.Kind
		}
		if canPutBack(s) {
			for _, e := range s.Home.Entries {
				if !slices.Contains(sv.Back, e.Agent) {
					sv.Back = append(sv.Back, e.Agent)
				}
			}
		}
		// linked from a folder elsewhere is what the library's entry is, not
		// what was written down when it came in: a linked folder moved in by
		// hand is the library's own now, and Remove moves it to the backups
		// (#595)
		if p := skillDir(s.Name); linked(p) {
			if sv.Kind != "folder" || realDir(s.Source.Dir) != realDir(p) {
				sv.Kind, sv.Source = "folder", realDir(p)
			}
		} else if _, err := os.Lstat(p); err == nil && sv.Kind == "folder" {
			sv.Kind, sv.Source = "", ""
		}
		// kept in ~/.agents/skills by the user, or put there by the
		// setting: every agent reading that folder has it
		sv.Shared = sharedEntry(s.Name)
		if sv.Shared != "" {
			sv.SharedElsewhere = !within(realDir(skillDir(s.Name)), realDir(sharedSkillsDir()))
		}
		if sv.Shared != "" || l.inSharedHere(s) {
			for _, t := range targets {
				if t.Skills != "" && (t.readsSharedDir() || realDir(t.Skills) == realDir(sharedSkillsDir())) {
					sv.Always = append(sv.Always, t.Agent.ID)
				}
			}
		}
		if o, ok := ccSwitchOrigin(s); ok {
			o.Path = ""
			sv.Origin = o.String()
		} else if o, ok := lockOrigin(s); ok {
			// one the skills CLI installed: the row says where its lock
			// says it came from (#4645)
			sv.Origin = o.String()
		}
		if b, err := os.ReadFile(filepath.Join(skillDir(s.Name), "SKILL.md")); err == nil {
			m := parseMeta(b)
			sv.Description, sv.Manual, sv.FrontmatterError = m.Description, m.Manual, m.FrontmatterError
			sv.Calls = l.callViews(s, b)
		} else {
			sv.Missing = true
		}
		sv.Check = lastCheck(s.Name)
		sv.Edited, _ = l.editState(s, targets)
		sv.Gone = s.Gone
		v.Skills = append(v.Skills, sv)
	}
	v.FoundServers = foundServersOf(l, targets)
	for i := range v.FoundServers {
		v.FoundServers[i].Icon = v.iconOf(l, v.FoundServers[i].Server)
	}
	v.FoundHooks = foundHooksOf(l, targets)
	v.NewSkills = newSkills(l)
	v.CheckFolders = l.addedFromFolders()
	v.Projects = projectViews(l, problems)
	if v.ClaudeInstalled = ReadClaudeInstalled(); v.ClaudeInstalled == nil {
		v.ClaudeInstalled = []ClaudePluginView{}
	}
	v.SkillGroups = l.skillGroups()
	v.CheckDue = checkDue(l)
	v.PluginCheckDue = pluginCheckDue(l)
	if glance {
		return v, nil
	}
	// the agents' skill folders are read through without the lock, so a
	// change made meanwhile doesn't wait on them: what they show is read
	// from the library as it was loaded
	forget()
	mu.Unlock()
	locked = false
	behind := l.behind(targets)
	for i := range v.Skills {
		v.Skills[i].Behind = behind[v.Skills[i].Name]
	}
	v.FoundSkills = foundSkills(l)
	v.SameNameSkills = sameNameSkills(l)
	v.NewFoundSkills = l.newFound(v.FoundSkills)
	v.TakeOverDirect = l.takeOverDirect()
	return v, nil
}

// ---- servers --------------------------------------------------------------

// SaveServer adds a server, or replaces the one called old (renaming it).
func SaveServer(old string, s Server) (*Result, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	// saved, even as it was, it is checked again if it had failed
	defer forgetFailed(s.Name)
	return changeMCP(func(l *Library) error {
		if s.Name != old && l.server(s.Name) != nil {
			return fmt.Errorf("the library already has a server called %s", s.Name)
		}
		if old != "" {
			i := slices.IndexFunc(l.MCP, func(x *Server) bool { return x.Name == old })
			if i < 0 {
				return fmt.Errorf("no server called %s", old)
			}
			// magpie's sign-in goes with a renamed server, before the agents
			// are given it under its new name
			if old != s.Name {
				if err := mcpauth.Rename(old, s.Name); err != nil {
					return err
				}
			}
			// the tools turned off stay, the editor not sending them
			if s.DisabledTools == nil {
				s.DisabledTools = l.MCP[i].DisabledTools
			}
			if s.ShownTools == nil {
				s.ShownTools = l.MCP[i].ShownTools
			}
			if s.ToolDefaults == nil {
				s.ToolDefaults = l.MCP[i].ToolDefaults
			}
			// so do the accounts, which have calls of their own
			if s.Accounts == nil && s.Account == "" {
				s.Accounts, s.Account = l.MCP[i].Accounts, l.MCP[i].Account
				_ = s.checkAccounts()
			}
			// a plugin's server stays the plugin's, and on this computer
			if p := l.MCP[i].Plugin; p != "" && s.Plugin == "" {
				s.Plugin, s.Local = p, true
			}
			// still off, it still knows whom to give it back to
			if len(s.Agents) == 0 && !s.Hidden {
				s.Hidden, s.Paused = l.MCP[i].Hidden, l.MCP[i].Paused
			}
			// a Remote magpie's router stays its own while it is at the
			// provider's address and key (bridge_mcp.go)
			keptBridge(l.MCP[i], &s)
			// its own icon is set by SetServerIcon alone
			s.OwnIcon = l.MCP[i].OwnIcon
			l.MCP = slices.Delete(l.MCP, i, i+1)
			if old != s.Name {
				l.renameProjectServers(old, s.Name)
				l.renameOwn(old, s.Name)
			}
		}
		if old == "" {
			s.OwnIcon = ""
		}
		s.Agents = slices.Sorted(slices.Values(s.Agents))
		l.MCP = append(l.MCP, &s)
		return nil
	})
}

// ServerAgents sets which agents get a server.
func ServerAgents(name string, agents []string) (*Result, error) {
	return changeMCP(func(l *Library) error {
		s := l.server(name)
		if s == nil {
			return fmt.Errorf("no server called %s", name)
		}
		s.Agents = slices.Sorted(slices.Values(agents))
		return nil
	})
}

// EveryServerAgents gives every server in the library to the agents named,
// or takes every one from them, in one write rather than one for each
// server (#475). An agent not named keeps what it has, as with a server's
// All chip; on gives an agent only the servers it can reach (no SSE for
// Codex, no remote one for Claude Desktop), as its chips can't be lit for
// the others.
func EveryServerAgents(agents []string, on bool) (*Result, error) {
	if len(agents) == 0 {
		return nil, fmt.Errorf("no agents to give the servers to")
	}
	return serversAgents(nil, agents, on)
}

// SomeServersAgents does as EveryServerAgents for the servers named alone:
// the ones picked on the page (#1027).
func SomeServersAgents(names, agents []string, on bool) (*Result, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("no servers to give the agents")
	}
	if len(agents) == 0 {
		return nil, fmt.Errorf("no agents to give the servers to")
	}
	return serversAgents(names, agents, on)
}

// serversAgents gives the servers named, or every one when none are, to
// the agents, or takes them from them.
func serversAgents(names, agents []string, on bool) (*Result, error) {
	return changeMCP(func(l *Library) error {
		for _, name := range names {
			if l.server(name) == nil {
				return fmt.Errorf("no server called %s", name)
			}
		}
		var r reach
		if on {
			r = reachNow(l)
		} else {
			agents = withTwins(agents, "mcp") // twins.go
		}
		for _, s := range l.MCP {
			if names != nil && !slices.Contains(names, s.Name) {
				continue
			}
			// an agent's every server leaves out a plugin's hidden from
			// every agent on the Plugins page; named, it is shown
			if names == nil && on && s.Hidden {
				continue
			}
			kept := slices.DeleteFunc(slices.Clone(s.Agents), func(a string) bool { return slices.Contains(agents, a) })
			for _, a := range agents {
				if on && r.takes(a, s) {
					kept = append(kept, a)
				} else if on && slices.Contains(s.Agents, a) {
					kept = append(kept, a) // one it has already stays, whatever it says of it
				}
			}
			s.Agents = slices.Sorted(slices.Values(kept))
		}
		return nil
	})
}

// reach is which agents a server can be given: those whose MCP file
// supports it, a stopped distro's by what magpie last knew of them, and
// one on another computer (remote_agents.go) any the router serves.
type reach struct {
	mcp     map[string]*mcpFile
	targets map[string]*Target
	shapes  map[string]*shape
	// away are the agents on another computer syncing this library
	// (elsewhere.go), in shapes: a server kept to this one (Local) never
	// reaches them
	away     map[string]bool
	remote   []string
	order    []string // every agent it knows, as found
	hub      bool
	hubReady map[string]bool
}

func (r reach) hidden(id string, hidden []string) bool {
	if t := r.targets[id]; t != nil {
		return hiddenTarget(t, hidden)
	}
	return slices.Contains(hidden, id)
}

func reachNow(l *Library) reach {
	r := reach{mcp: map[string]*mcpFile{}, targets: map[string]*Target{}, shapes: map[string]*shape{}, away: map[string]bool{}, hub: l.MCPHub, hubReady: map[string]bool{}}
	ts, asleep := targetsAsleep(false)
	for _, t := range ts {
		r.targets[t.Agent.ID] = t
		if t.MCP != nil {
			r.mcp[t.Agent.ID] = t.MCP
			r.order = append(r.order, t.Agent.ID)
			if l.MCPHub {
				r.hubReady[t.Agent.ID] = false
				a := l.Applied[t.Agent.ID]
				if a == nil {
					a = &Applied{}
				}
				if entries, err := t.MCP.entries(); err == nil {
					r.hubReady[t.Agent.ID] = l.hubWhy(t, a, entries, l.hubServerFor(t)) == ""
				}
			}
		}
	}
	for _, a := range asleep {
		if sh := shapeOf(a); sh != nil {
			r.shapes[a.ID] = sh
			r.order = append(r.order, a.ID)
			if l.MCPHub {
				// a library server called magpie keeps it off the router
				// too; its file isn't read, so the distro stays asleep
				r.hubReady[a.ID] = l.server(HubEntry) == nil
			}
		}
	}
	remotes := l.remotes()
	for _, a := range awayAgents(func(id string) bool {
		return r.mcp[id] != nil || r.shapes[id] != nil || slices.Contains(remotes, id)
	}) {
		id := a.ID
		r.shapes[id] = a.Shape
		r.away[id] = true
		r.order = append(r.order, id)
		if l.MCPHub {
			r.hubReady[id] = l.server(HubEntry) == nil
		}
	}
	for _, id := range remotes {
		if r.mcp[id] == nil && r.shapes[id] == nil {
			r.remote = append(r.remote, id)
			r.order = append(r.order, id)
		}
	}
	return r
}

func (r reach) takes(a string, s *Server) bool {
	if r.away[a] && s.Local {
		return false
	}
	if r.mcp[a] != nil && r.mcp[a].supports(s) == nil || r.shapes[a] != nil && r.shapes[a].reaches(s) ||
		slices.Contains(r.remote, a) && inHub(s, a) {
		return true
	}
	// The router dials the server and expands its references in memory,
	// so an agent need only support the router's HTTP entry (#5227)
	if !r.hub || !inHub(s, a) {
		return false
	}
	if ready, ok := r.hubReady[a]; ok && !ready {
		return false
	}
	if f := r.mcp[a]; f != nil {
		return f.supports(&Server{Transport: "http"}) == nil
	}
	sh := r.shapes[a]
	return sh != nil && sh.MCP != "" && !sh.NoRemote
}

// RemoveServer takes a server out of the library and out of every agent
// magpie gave it to.
func RemoveServer(name string) (*Result, error) {
	res, err := changeMCP(func(l *Library) error { return removeServer(l, name) })
	if err == nil {
		// its sign-in goes with it, and when it was first seen: one added
		// again by the name is new (mcp_unused.go)
		_ = mcpauth.Forget(name)
		forgetSeen(name)
	}
	return res, err
}

// RemoveServers takes the servers named out of the library and every agent
// in one write (#1027), each as RemoveServer does: only the entries magpie
// wrote (Applied) leave the agents' files, a server of the agent's own by
// another name stays, and each one's sign-in goes with it. One that can't
// be taken out stays, and is said in Unremoved.
func RemoveServers(names []string) (*Result, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("no servers to remove")
	}
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	var failed []Problem
	var gone []string
	res, err := changeMCP(func(l *Library) error {
		failed, gone = nil, nil
		for _, name := range names {
			if err := removeServer(l, name); err != nil {
				failed = append(failed, Problem{What: "mcp:" + name, Error: err.Error()})
			} else {
				gone = append(gone, name)
			}
		}
		if len(failed) == len(names) {
			return errors.New(failed[0].Error)
		}
		return nil
	})
	if err == nil {
		for _, name := range gone {
			_ = mcpauth.Forget(name)
		}
		forgetSeen(gone...)
	}
	if res != nil {
		res.Unremoved = failed
	}
	return res, err
}

// removeServer takes a server out of l and its projects; its icon goes
// with it, unless another server runs the same thing.
func removeServer(l *Library, name string) error {
	i := slices.IndexFunc(l.MCP, func(x *Server) bool { return x.Name == name })
	if i < 0 {
		return fmt.Errorf("no server called %s", name)
	}
	k := serverKey(l.MCP[i])
	if b := l.MCP[i].Bridge; b != "" {
		// a Remote magpie's router taken out: its editor's switch is off
		l.BridgesOn = slices.DeleteFunc(l.BridgesOn, func(id string) bool { return id == b })
	}
	l.MCP = slices.Delete(l.MCP, i, i+1)
	for _, p := range l.Projects {
		delete(p.Servers, name)
	}
	if !slices.ContainsFunc(l.MCP, func(x *Server) bool { return serverKey(x) == k }) {
		delete(l.Icons, k)
	}
	return nil
}

// ImportServer takes a server the agents have into the library: the agents
// that have it as it is get the library's from then on, the same entry.
func ImportServer(name string) (*Result, error) {
	return change(func(l *Library) error { return importServer(l, foundServers(l), name) })
}

// ImportServers is ImportServer for several servers at once, written to
// the agents once: the Select of "In your agents" brings in the ones
// picked. One that can't be brought in is said in Unimported, and the
// others are brought in all the same.
func ImportServers(names []string) (*Result, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("no servers to bring in")
	}
	var failed []Problem
	res, err := change(func(l *Library) error {
		found := foundServers(l)
		for _, name := range names {
			if err := importServer(l, found, name); err != nil {
				failed = append(failed, Problem{What: "mcp:" + name, Error: err.Error()})
			}
		}
		if len(failed) == len(names) {
			return errors.New(failed[0].Error)
		}
		return nil
	})
	if res != nil {
		res.Unimported = failed
	}
	return res, err
}

func importServer(l *Library, found []Found, name string) error {
	if l.server(name) != nil { // named twice in one batch
		return fmt.Errorf("the library has a server called %s already", name)
	}
	for _, f := range found {
		if f.Server.Name != name {
			continue
		}
		s := f.Server
		s.Agents = slices.Sorted(slices.Values(s.Agents))
		l.MCP = append(l.MCP, s)
		for _, id := range s.Agents {
			a := l.applied(id)
			if !slices.Contains(a.MCP, name) {
				a.MCP = append(a.MCP, name)
			}
		}
		return nil
	}
	return fmt.Errorf("no agent has a server called %s that the library hasn't", name)
}

// RemoveFoundServer takes a server the agents have of their own out of
// every agent that has it as it is (#1618), without bringing it into the
// library first: its entry goes from each file the agent reads servers
// from (dsh's other profiles, Claude Desktop's Claude-3p file, Pi's other
// mcp.json too), each file copied to the backups before it is written, and
// the rest of each file — the user's other servers, their keys, comments —
// left as it is. Another server by that name (Others) is another server
// and stays. One the agent's app puts back each time it starts (Own) is
// left: taking it out wouldn't last. A file that can't be read now is
// never written: what it holds is unknown, not nothing.
func RemoveFoundServer(name string) (*Result, error) {
	return change(func(l *Library) error {
		found := foundServers(l)
		i := slices.IndexFunc(found, func(f Found) bool { return f.Server.Name == name })
		if i < 0 {
			return fmt.Errorf("no agent has a server called %s that the library hasn't", name)
		}
		f := found[i]
		if f.Own {
			return fmt.Errorf("%s is put there by the agent's app itself, each time it starts: taking it out wouldn't last", name)
		}
		b := l.kept
		if b == nil {
			b = newBackups()
			l.kept = b
		}
		for _, id := range f.Server.Agents {
			t := targetByID(id)
			if t == nil || t.MCP == nil {
				continue
			}
			if err := removeFoundEntry(t.MCP, id, name, b); err != nil {
				return fmt.Errorf("%s: %w", t.Agent.Name, err)
			}
		}
		return nil
	})
}

// removeFoundEntry takes the server by that name out of the agent's MCP
// file and the files read with it, each backed up first.
func removeFoundEntry(mf *mcpFile, id, name string, b *backups) error {
	extra := make([]*mcpFile, 0, len(mf.Extra))
	for _, p := range mf.Extra {
		extra = append(extra, &mcpFile{Path: p, Format: mf.Format})
	}
	// every file read before any is written: one that doesn't parse stops
	// it all, with nothing changed
	es, err := mf.entries()
	if err != nil {
		return err
	}
	in := es[name] != nil || mf.holds(name)
	var inExtra []*mcpFile
	for _, x := range extra {
		xes, err := x.entries()
		if err != nil {
			return err
		}
		if xes[name] != nil {
			inExtra = append(inExtra, x)
		}
	}
	if in {
		for _, p := range mf.files() {
			if err := b.keep(id, p); err != nil {
				return err
			}
		}
		if err := mf.del(name); err != nil {
			return err
		}
	}
	for _, x := range inExtra {
		if err := b.keep(id, x.Path); err != nil {
			return err
		}
		if err := x.del(name); err != nil {
			return err
		}
	}
	// read back: a server left in a file the agent reads is said, not
	// reported gone
	if have, err := mf.read(); err != nil {
		return err
	} else if have[name] != nil {
		return fmt.Errorf("%s is still in %s", name, mf.Path)
	}
	return nil
}
