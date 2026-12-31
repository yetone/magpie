package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/edit"
)

// Project is a folder of the user's whose agents get some of the library's
// skills there, as the project's own: each is placed in the folder the
// agent reads a project's skills from, and kept out of git.
type Project struct {
	Dir string `json:"dir"`
	// Copy puts copies of the skills there, not links to the library's
	// (for Windows, or a folder synced or shared where a link won't do);
	// a copy is made again when the library's skill changes
	Copy bool `json:"copy,omitempty"`
	// Skills are the library's skills the project has, and for which agents
	Skills map[string][]string `json:"skills,omitempty"`
	// Placed are the entries magpie put in the folder (.claude/skills/pdf),
	// the only ones it ever takes away
	Placed []string `json:"placed,omitempty"`
	// Made are the folders magpie made to place them in, taken away again
	// once they're empty; Gitignore is whether it made the .gitignore
	Made      []string `json:"made,omitempty"`
	Gitignore bool     `json:"gitignore,omitempty"`
	// Servers are the library's MCP servers the project has, and for which
	// agents (project_mcp.go)
	Servers map[string][]string `json:"servers,omitempty"`
	// Wrote are, by the project's file (.mcp.json), the servers magpie
	// wrote in it, the only entries it ever takes out
	Wrote map[string][]string `json:"wrote,omitempty"`
	// Startup are, by the project's file, the startup timeout magpie
	// wrote in each server's entry there (Codex's startup_timeout_sec):
	// one other than this is the user's
	Startup map[string]map[string]float64 `json:"startup,omitempty"`
	// Calls are, by the project's file, the tool timeout magpie wrote in
	// each server's entry there, as Applied's
	Calls map[string]map[string]float64 `json:"calls,omitempty"`
	// Direct are, by the project's file, the tools magpie declared whole in
	// each server's entry there, as Applied's
	Direct map[string]map[string][]string `json:"direct,omitempty"`
	// MadeFiles are the files magpie made to write servers in, listed in
	// the .gitignore and taken away again once nothing's left in them
	MadeFiles []string `json:"madeFiles,omitempty"`
	// ServersOff and SkillsOff are global servers and skills (given to
	// the agents themselves) the project turns off, and for which agents
	// (project_scope.go)
	ServersOff map[string][]string `json:"serversOff,omitempty"`
	SkillsOff  map[string][]string `json:"skillsOff,omitempty"`
	// Claude is what magpie wrote in Claude Code's own record of the
	// project (~/.claude.json): the router's entry, servers turned off
	Claude *claudeLocal `json:"claude,omitempty"`
	// CodexOff are the servers magpie turned off in the project's
	// .codex/config.toml, Overrides the skills it turned off in
	// .claude/settings.local.json
	CodexOff  []string `json:"codexOff,omitempty"`
	Overrides []string `json:"overrides,omitempty"`
	// Trees are the project's folder in each other worktree of its git
	// repository, given the project's set, with what magpie put in each
	Trees []*Project `json:"trees,omitempty"`
	// MainOnly keeps the project's set to this checkout: the
	// repository's other worktrees get none of it, and what magpie put
	// there comes out (#7252)
	MainOnly bool `json:"mainOnly,omitempty"`
	// Subagents are the library's subagents the project has, and for which
	// agents; AgentFiles the files magpie wrote for them, by their hash
	// (project_subagents.go)
	Subagents  map[string][]string `json:"subagents,omitempty"`
	AgentFiles []SubagentFile      `json:"agentFiles,omitempty"`
	// Hooks are the library's hooks the project has on their own, and for
	// which agents, written into each agent's project hooks file like
	// those of its plugins (HookRecs; project_plugins.go)
	Hooks map[string][]string `json:"hooks,omitempty"`
	// Instr is the project's own instructions, InstrAgents the agents
	// whose project file they're written into, InstrFiles the files
	// magpie wrote them in (project_instructions.go)
	Instr       string      `json:"instr,omitempty"`
	InstrAgents []string    `json:"instrAgents,omitempty"`
	InstrFiles  []InstrFile `json:"instrFiles,omitempty"`
	// InstrWith names the projects that share one text (yue_chen_0218 on
	// X): each project with the same InstrWith keeps the same Instr, and
	// a change to one's reaches them all; each keeps its own InstrAgents
	// and files. "" shares with none (project_instructions.go)
	InstrWith string `json:"instrWith,omitempty"`
	// Plugins are the library's plugins the project has, and for which
	// agents: each part goes to those of them that take it in a project,
	// beside the project's own (project_plugins.go). HookRecs are, by
	// agent, the hook entries magpie wrote in the project's file for them
	Plugins  map[string][]string    `json:"plugins,omitempty"`
	HookRecs map[string][]HookEntry `json:"hookRecs,omitempty"`
	// ClaudePlugins are the plugins Claude Code has installed that the
	// project turns on for itself, ClaudeWrote the enabledPlugins keys
	// magpie wrote for them in .claude/settings.local.json, the only
	// ones it takes out (project_claude_plugins.go)
	ClaudePlugins []string `json:"claudePlugins,omitempty"`
	ClaudeWrote   []string `json:"claudeWrote,omitempty"`
	// Pi are the Pi packages the project wants in its .pi/settings.json by
	// source ("on" or "off"), PiRecs the entries magpie wrote or adopted
	// (project_pi.go)
	Pi     map[string]string `json:"pi,omitempty"`
	PiRecs []PiRec           `json:"piRecs,omitempty"`
	// PiNotCarried are what another build kept in the project's pi that
	// magpie has no place for, kept as read (project_shapes.go)
	PiNotCarried []PiNotCarried `json:"piNotCarried,omitempty"`
	// reshaped: claudePlugins or pi was read in another build's shape;
	// piFromOld the Pi sources read so, which another build declared in
	// the project's file; piStrays: pi held v0.1.4702's literals
	// (project_shapes.go)
	reshaped  bool
	piFromOld map[string]bool
	piStrays  bool
}

// projectSkillsDirs is where, in a project, each agent reads skills of its
// own from — only an agent that does: Claude Code its .claude/skills, and
// those that read the shared .agents/skills (Codex from where it runs to
// the repository's root, Gemini CLI, OpenCode, Pi, Cursor, Copilot, Antigravity,
// Kimi Code, Goose and Grok Build, Droid — docs.factory.com/cli/configuration/
// skills — and Cline's CLI, which reads .clinerules, .cline and .agents
// skills folders in the workspace, @cline/shared 3.0.70, and Dim, which
// reads <cwd>/.agents/skills, arcships/dim's skills catalog) that one, so that
// one folder serves them all. Qoder (and Qoder CN) read .qoder/skills
// (getProjectSkillsDir, @qoder-ai/qodercli 1.1.69, whose .agents/skills
// a setting can turn off), CodeBuddy Code .codebuddy/skills
// (getProjectSkillsDir, @tencent-ai/codebuddy-code 2.164.0) and Command
// Code .commandcode/skills (commandcode.ai/docs/skills), TRAE CN
// .trae/skills (its workbench's joinPath(workspace, ".trae", "skills"),
// 2.3.105403; docs.trae.cn/ide_skills), Juggler .juggler/skills, before
// .agents/skills (SkillRoots in cmd/juggler/core/skills.go, v0.8.5; it
// skips a link in either, so its own takes copies), Qwen Code .qwen/skills
// (getSkillsBaseDirs in packages/core/src/skills/skill-manager.ts, QwenLM/
// qwen-code 0011d3aa, with .agents/skills; createProjectResourcePaths in
// v1.0.0-preview.2, whose .agents/skills a setting turns on). DeepSeek
// Harness reads <projectRoot>/.dsh/skills and <projectRoot>/.agents/skills, the
// project root being the nearest folder up from where it runs with a .git
// in it, else that folder itself (the provider's roots and findProjectRoot,
// @deepseek-ai/dsh-skill-filesystem 0.2.1-rc.5, mounted by dsh-base's
// cordis.patch.yml in every profile; the same since 0.0.1-rc.3), so it is
// given the shared one. A project folder inside a repository but not at
// its root isn't read by dsh: run there, it looks in the repository's
// root (#5172). Bub reads <workspace>/.agents/skills (iter_skill_roots,
// bub/skills.py 0.6.2). Zed reads <worktree>/.agents/skills once the user
// trusts the worktree (docs/src/ai/skills.md "Project-local Skills and
// Trust", zed-industries/zed v1.33.0). oh-my-pi's native discovery walks
// project ancestors for .omp/skills (loadSkills, can1357/oh-my-pi
// e045d0a1); unlike its shared .agents/skills support, the native folder
// does not need version 11 or skills.enableAgentsProject. MiMo Code, Crush and ZCode say of no project
// folder magpie can rely on.
var projectSkillsDirs = map[string]string{
	"claude":      ".claude/skills",
	"codex":       ".agents/skills",
	"gemini":      ".agents/skills",
	"opencode":    ".agents/skills",
	"pi":          ".agents/skills",
	"omp":         ".omp/skills",
	"cursor":      ".agents/skills",
	"copilot":     ".agents/skills",
	"agy":         ".agents/skills",
	"antigravity": ".agents/skills",
	"kimi":        ".agents/skills",
	"goose":       ".agents/skills",
	"grok":        ".agents/skills",
	"droid":       ".agents/skills",
	"cline":       ".agents/skills",
	"dsh":         ".agents/skills",
	"dsh-desktop": ".agents/skills",
	"ds-bot":      ".agents/skills",
	"dim":         ".agents/skills",
	"bub":         ".agents/skills",
	"qoder":       ".qoder/skills",
	"qoder-cn":    ".qoder/skills",
	"codebuddy":   ".codebuddy/skills",
	"commandcode": ".commandcode/skills",
	"trae-cn":     ".trae/skills",
	"juggler":     ".juggler/skills",
	"qwen":        ".qwen/skills",
	"zed":         ".agents/skills",
}

// ProjectSkillsDir is the folder, in a project, an agent reads its skills
// from: "" for one magpie can't give a project's skills to.
func ProjectSkillsDir(agent string) string { return projectSkillsDirs[agent] }

func (l *Library) project(dir string) *Project {
	for _, p := range l.Projects {
		if p.Dir == dir {
			return p
		}
	}
	return nil
}

// The .gitignore lines magpie keeps between these two, and only there.
const (
	ignoreBegin = "# >>> magpie: library skills placed here (magpie adds and removes these lines) >>>"
	ignoreEnd   = "# <<< magpie <<<"
)

// syncProjects places the library's skills in every project as it says.
func (l *Library) syncProjects(res *Result) {
	l.syncProjectsWith(res, nil, false)
}

func (l *Library) findTarget(id string) *Target {
	if l.hasSyncTargets {
		for _, t := range l.syncTargets {
			if t.Agent.ID == id {
				return t
			}
		}
		return nil
	}
	return targetByID(id)
}

func (l *Library) allEveryTarget() []*Target {
	if l.hasSyncEveryTarget {
		return l.syncEveryTarget
	}
	return everyTarget()
}

func (l *Library) projectsNeedTargets() bool {
	hubActive := l.MCPHub && l.server(HubEntry) == nil
	for _, p := range l.Projects {
		if len(offFor(p.ServersOff, "codex")) > 0 {
			return true
		}
		if hubActive && (len(p.Servers) > 0 || len(p.ServersOff) > 0 || len(p.Plugins) > 0) {
			return true
		}
	}
	return false
}

func (l *Library) projectsNeedInstr() bool {
	for _, p := range l.Projects {
		if len(p.InstrAgents) > 0 && markersOut(strings.TrimSpace(strings.ReplaceAll(p.Instr, "\r\n", "\n"))) != "" {
			return true
		}
	}
	return false
}

func (l *Library) syncProjectsWith(res *Result, all []*Target, haveAll bool) {
	if len(l.Projects) == 0 {
		return
	}
	workers := syncWorkersFn(l.bg)
	if haveAll {
		l.syncTargets, l.hasSyncTargets = all, true
		defer func() { l.syncTargets, l.hasSyncTargets = nil, false }()
	} else if workers > 1 && l.projectsNeedTargets() {
		l.syncTargets, l.hasSyncTargets = Targets(), true
		defer func() { l.syncTargets, l.hasSyncTargets = nil, false }()
	}
	if l.projectsNeedInstr() {
		l.syncEveryTarget, l.hasSyncEveryTarget = everyTarget(), true
		defer func() { l.syncEveryTarget, l.hasSyncEveryTarget = nil, false }()
	}
	if workers <= 1 {
		for _, p := range l.Projects {
			l.syncProject(p, res)
		}
		return
	}
	// Pre-warm specNames (only when a project uses a spec agent) and shared
	// library skill hashes before workers start so concurrent projects and
	// worktrees never duplicate source skill hashing.
	if l.projectsUseSpecAgents() {
		l.agentNames()
	}
	l.prewarmProjectHashes(workers)

	var groups [][]int
	if len(l.Projects) == 1 {
		groups = [][]int{{0}}
	} else {
		groups = projectRepoGroups(l.Projects)
	}
	sem := make(chan struct{}, workers)
	l.syncSem = sem
	defer func() { l.syncSem = nil }()

	perProject := make([]Result, len(l.Projects))
	if len(groups) == 1 {
		// Single repository group: hold one slot for this goroutine so
		// syncTrees can use the remaining workers-1 slots cleanly.
		sem <- struct{}{}
		defer func() { <-sem }()
		for _, idx := range groups[0] {
			l.syncProject(l.Projects[idx], &perProject[idx])
		}
	} else {
		ch := make(chan []int, len(groups))
		for _, g := range groups {
			ch <- g
		}
		close(ch)
		n := workers
		if n > len(groups) {
			n = len(groups)
		}
		var (
			wg        sync.WaitGroup
			panicMu   sync.Mutex
			panicked  bool
			firstPVal any
		)
		wg.Add(n)
		for range n {
			sem <- struct{}{}
			go func() {
				defer func() {
					if r := recover(); r != nil {
						panicMu.Lock()
						if !panicked {
							panicked = true
							firstPVal = r
						}
						panicMu.Unlock()
					}
					<-sem
					wg.Done()
				}()
				for grp := range ch {
					for _, idx := range grp {
						l.syncProject(l.Projects[idx], &perProject[idx])
					}
				}
			}()
		}
		wg.Wait()
		if panicked {
			panic(firstPVal)
		}
	}
	for i := range perProject {
		res.Problems = append(res.Problems, perProject[i].Problems...)
	}
}

func (l *Library) syncProject(p *Project, res *Result) {
	l.pruneSkillsOff(p)
	if fi, err := os.Stat(p.Dir); err != nil || !fi.IsDir() {
		if len(p.Skills) > 0 || len(p.Servers) > 0 || len(p.Subagents) > 0 || len(p.Plugins) > 0 || len(p.Hooks) > 0 || len(p.ClaudePlugins) > 0 || len(p.Pi) > 0 || len(p.ServersOff) > 0 || len(p.SkillsOff) > 0 || p.Instr != "" && len(p.InstrAgents) > 0 || p.holds() {
			res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:", Error: "the folder is gone"})
		}
		return
	}
	// the parts of its plugins are given as its own are, for this sync:
	// what it has of its own is kept as it was
	own := [3]map[string][]string{p.Skills, p.Servers, p.Subagents}
	p.Skills, p.Servers, p.Subagents = l.withPlugins(p)
	defer func() { p.Skills, p.Servers, p.Subagents = own[0], own[1], own[2] }()
	hubs := l.projectHubs(p)
	l.syncFolder(p, res, hubs)
	l.syncClaudeLocal(p, hubs["claude"], func(what string, err error) {
		res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:" + what, Error: err.Error()})
	})
	l.syncTrees(p, res, hubs)
	if err := p.keepOutOfGit(); err != nil {
		res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:", Error: "keeping it out of git: " + err.Error()})
	}
}

// syncFolder places the project's skills and writes its servers, and what
// it turns off, in one folder: the project's, or its folder in another
// worktree (syncTrees), whose agents are given the same hub entries.
func (l *Library) syncFolder(p *Project, res *Result, hubs map[string]*Server) {
	fail := func(name string, err error) {
		res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:" + name, Error: err.Error()})
	}
	want := map[string]string{} // entry → the skill
	// the entries given as copies: all of them in a project that takes
	// copies, else those an agent reads that skips magpie's link there
	// (projectCopies): Antigravity's on every system, and on Windows a
	// junction, magpie's link without the right to make a symlink
	copies := map[string]bool{}
	// and the name each is given under, where an agent reading it drops
	// the skill's own (skill_specname.go): one folder, one name for all
	as := map[string]string{}
	for name, agents := range p.Skills {
		if s := l.skill(name); s == nil || s.Dangling { // none, or its source is gone (skill_dangling.go)
			continue
		}
		for _, id := range agents {
			if d := ProjectSkillsDir(id); d != "" {
				e := d + "/" + name
				want[e] = name
				copies[e] = copies[e] || p.Copy || projectCopies(id)
				if as[e] == "" || specAgents[id] {
					as[e] = l.nameFor(id, name)
				}
			}
		}
	}
	guard := p.guard()
	var placed []string
	for _, e := range p.Placed {
		if _, ok := want[e]; ok {
			continue
		}
		name, abs := filepath.Base(filepath.FromSlash(e)), filepath.Join(p.Dir, filepath.FromSlash(e))
		if !ours(abs, name) {
			continue // gone, or the user's own by now: forgotten, left as it is
		}
		if err := guard.inside(filepath.Dir(abs)); err != nil {
			fail(name, err)
			placed = append(placed, e)
			continue
		}
		if err := unlink(abs); err != nil {
			fail(name, err)
			placed = append(placed, e)
		}
	}
	entries := slices.Sorted(func(yield func(string) bool) {
		for e := range want {
			if !yield(e) {
				return
			}
		}
	})
	for _, e := range entries {
		name := want[e]
		abs := filepath.Join(p.Dir, filepath.FromSlash(e))
		switch err := p.place(e, name, copies[e], as[e], guard, l.libHash, l.untouched[abs]); {
		case err == nil:
			placed = append(placed, e)
		case errors.Is(err, errForeign):
			fail(name, fmt.Errorf("%s is in the project already and isn't magpie's: it's left as it is", e))
		default:
			fail(name, err)
			if ours(abs, name) {
				placed = append(placed, e)
			}
		}
	}
	sort.Strings(placed)
	p.Placed = placed
	l.syncProjectMCP(p, hubs, func(what string, err error) {
		res.Problems = append(res.Problems, Problem{Agent: p.Dir, What: "project:" + what, Error: err.Error()})
	}, func(what string, err error) {
		res.unfit(p.Dir, "project:"+what, err)
	})
	l.syncSkillsOff(p, fail)
	l.syncProjectSubagents(p, func(what string, err error) { fail(what, err) })
	l.syncProjectInstr(p, fail)
	l.syncProjectHooks(p, fail)
	l.syncProjectClaudePlugins(p, fail)
	l.syncProjectPi(p, fail)
	p.tidy()
}

// keepOutOfGit keeps what magpie placed in the project, and in its folder
// in each other worktree, out of git: in the repository's info/exclude,
// never in a file of the project's (project_git.go). The lines an older
// magpie wrote in the project's .gitignore come out of it, and a
// .gitignore it made goes; a folder outside git gets nothing.
func (p *Project) keepOutOfGit() error {
	if err := p.writeIgnore(); err != nil {
		return fmt.Errorf(".gitignore: %w", err)
	}
	g, ok := gitOf(p.Dir)
	if !ok {
		return nil
	}
	entries := p.ignored()
	for _, t := range p.Trees {
		entries = append(entries, t.ignored()...)
	}
	return p.writeExclude(g, entries)
}

var errForeign = errors.New("not magpie's")

// place puts a skill at e in the project: a link to the library's, or a
// copy made again whenever the library's differs from it. Given a name it
// is a copy whose SKILL.md names it so (copyInAs).
func (p *Project) place(e, name string, asCopy bool, named string, guard *folderGuard, libHash func(string) string, untouched bool) error {
	asCopy = asCopy || named != ""
	abs := filepath.Join(p.Dir, filepath.FromSlash(e))
	// the entry is magpie's own link to the library: the folder it is in
	// is what must be the project's
	if err := guard.inside(filepath.Dir(abs)); err != nil {
		return err
	}
	if fi, err := os.Lstat(abs); err == nil {
		link := linkEntry(fi)
		if link {
			if !oursLink(abs, name) {
				return errForeign
			}
			// a copy stands for a link on Windows without the right to make one
			if !asCopy {
				return nil
			}
		} else {
			if !fi.IsDir() {
				return errForeign
			}
			m, ok := readCopyMark(abs)
			if !ok || !m.isOurs(name) {
				return errForeign
			}
			current, err := copyHoldsWithMark(abs, libHash(name), named, untouched, m, true)
			if err != nil {
				return err
			}
			if (asCopy || runtime.GOOS == "windows") && current {
				return nil
			}
		}
	}
	if err := p.mkdirs(filepath.Dir(abs)); err != nil {
		return err
	}
	if !asCopy {
		if err := unlink(abs); err != nil {
			return err
		}
		return link(abs, name)
	}
	return copyInAs(abs, name, named)
}

// evalSymlinks is filepath.EvalSymlinks; tests swap it to count resolutions.
var evalSymlinks = filepath.EvalSymlinks

// folderGuard caches project-root and folder containment checks within one
// sync or read pass, so a skills folder's parent is resolved once rather
// than once per skill.
type folderGuard struct {
	p    *Project
	root string
	rerr error
	done bool
	seen map[string]error
}

func (p *Project) guard() *folderGuard {
	return &folderGuard{p: p, seen: map[string]error{}}
}

func (g *folderGuard) rootDir() (string, error) {
	if !g.done {
		g.root, g.rerr = evalSymlinks(g.p.Dir)
		g.done = true
	}
	return g.root, g.rerr
}

func (g *folderGuard) inside(abs string) error {
	abs = filepath.Clean(abs)
	if err, ok := g.seen[abs]; ok {
		return err
	}
	err := g.insideUncached(abs)
	g.seen[abs] = err
	return err
}

func (g *folderGuard) insideUncached(abs string) error {
	root, err := g.rootDir()
	if err != nil {
		return err
	}
	return g.p.insideRoot(root, abs)
}

// inside is an error when abs, links followed, isn't in the project's
// folder. A project is often a repository someone else wrote, and a link
// in it (CLAUDE.md to ~/.zshrc, .claude to a folder anyone can read)
// would have magpie write the user's instructions, servers and keys
// wherever the link's author chose. A link to nothing is refused too:
// where a write through it lands can't be told before it is made.
func (p *Project) inside(abs string) error {
	root, err := evalSymlinks(p.Dir)
	if err != nil {
		return err
	}
	return p.insideRoot(root, abs)
}

func (p *Project) insideRoot(root, abs string) error {
	q, rest := filepath.Clean(abs), ""
	for {
		if _, err := os.Lstat(q); err == nil {
			break
		}
		up := filepath.Dir(q)
		if up == q {
			break
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = up
	}
	real, err := evalSymlinks(q)
	if err != nil {
		return fmt.Errorf("%s is a link to nothing: magpie leaves it as it is", p.rel(abs))
	}
	if real = filepath.Join(real, rest); !within(real, root) {
		return fmt.Errorf("%s leads out of the project, to %s: magpie leaves it as it is", p.rel(abs), real)
	}
	if rest == "" {
		if fi, err := os.Stat(real); err == nil {
			if why := notOpened(fi); why != "" {
				return fmt.Errorf("%s %s: magpie leaves it as it is", p.rel(abs), why)
			}
		}
	}
	return nil
}

// projectFileMost is the longest file of a project's that magpie opens.
// The ones agents read are a few KB.
const projectFileMost = 64 << 20

// notOpened is why something in a project isn't opened, "" for a file or
// a folder. An archive can carry a pipe, and opening one waits for ever for
// somebody to write in it, the library's page with it; a file mostly of
// nothing is small in an archive and as long as it likes once read.
func notOpened(fi os.FileInfo) string {
	switch {
	case fi.Mode()&(os.ModeNamedPipe|os.ModeSocket|os.ModeDevice|os.ModeCharDevice) != 0:
		return "is neither a file nor a folder"
	case !fi.IsDir() && fi.Size() > projectFileMost:
		return fmt.Sprintf("is over %d MB", projectFileMost>>20)
	}
	return ""
}

// mkdirs makes dir and the folders above it the project hasn't, noting
// which magpie made.
func (p *Project) mkdirs(dir string) error {
	var made []string
	for d := dir; d != p.Dir && strings.HasPrefix(d, p.Dir+string(filepath.Separator)); d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil {
			break
		}
		made = append(made, d)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, d := range made {
		rel, _ := filepath.Rel(p.Dir, d)
		if rel = filepath.ToSlash(rel); !slices.Contains(p.Made, rel) {
			p.Made = append(p.Made, rel)
		}
	}
	return nil
}

// tidy takes away the folders magpie made that are empty now, the deepest
// first; one with anything in it stays.
func (p *Project) tidy() {
	sort.Slice(p.Made, func(i, j int) bool { return len(p.Made[i]) > len(p.Made[j]) })
	var kept []string
	for _, rel := range p.Made {
		d := filepath.Join(p.Dir, filepath.FromSlash(rel))
		if es, err := os.ReadDir(d); err == nil && len(es) == 0 {
			if os.Remove(d) == nil {
				continue
			}
		} else if os.IsNotExist(err) {
			continue
		}
		kept = append(kept, rel)
	}
	sort.Strings(kept)
	p.Made = kept
}

// writeIgnore takes the lines an older magpie kept in the project's
// .gitignore, between its two lines, out of it; the rest of the file is
// the user's and stays. A .gitignore magpie made is taken away once
// nothing's left in it.
func (p *Project) writeIgnore() error {
	f := filepath.Join(p.Dir, ".gitignore")
	if _, err := os.Lstat(f); err == nil {
		if err := p.inside(f); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(f)
	if os.IsNotExist(err) {
		p.Gitignore = false
		return nil
	}
	if err != nil {
		return err
	}
	out := stripIgnore(string(b))
	if out == string(b) {
		return nil
	}
	if strings.TrimSpace(out) == "" && p.Gitignore {
		p.Gitignore = false
		return os.Remove(f)
	}
	return edit.WriteAtomic(f, []byte(out))
}

// stripIgnore is a .gitignore without magpie's lines, and the blank line
// left before them.
func stripIgnore(s string) string { return stripBlock(s, ignoreBegin) }

// ---- changing -------------------------------------------------------------

// AddProject adds a folder whose agents can be given library skills.
func AddProject(dir string) (*Result, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, fmt.Errorf("choose a project's folder")
	}
	dir = filepath.Clean(expand(dir))
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("%s isn't a folder's full path", dir)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%s isn't a folder", dir)
	}
	if err := notGlobal(dir); err != nil {
		return nil, err
	}
	return change(func(l *Library) error {
		for _, p := range l.Projects {
			if realDir(p.Dir) == realDir(dir) {
				return fmt.Errorf("%s is a project already", p.Dir)
			}
		}
		l.Projects = append(l.Projects, &Project{Dir: dir})
		return nil
	})
}

// notGlobal refuses a folder whose skills folders are an agent's own for
// every project: the home folder, where .claude/skills is Claude Code's.
func notGlobal(dir string) error {
	if realDir(dir) == realDir(home()) {
		return fmt.Errorf("the home folder's skills are every project's: give skills to the agents themselves instead")
	}
	// each path followed once, not once for each pair: every agent's
	// folder against every project folder name was ~16% of
	// internal/library's link lookups (#6903)
	skillsDirs := map[string]string{} // the real path, by the name in dir
	for _, d := range projectSkillsDirs {
		skillsDirs[d] = realDir(filepath.Join(dir, filepath.FromSlash(d)))
	}
	mcpFiles := map[string]string{}
	for _, f := range projectMCPFiles {
		mcpFiles[f.rel] = realDir(filepath.Join(dir, filepath.FromSlash(f.rel)))
	}
	targets := everyTarget()
	for _, t := range targets {
		if t.Skills == "" {
			continue
		}
		r := realDir(t.Skills)
		for d, real := range skillsDirs {
			if real == r {
				return fmt.Errorf("%s in there is %s's own skills folder", d, t.Agent.Name)
			}
		}
	}
	for _, t := range targets {
		if t.MCP == nil {
			continue
		}
		r := realDir(t.MCP.Path)
		for rel, real := range mcpFiles {
			if real == r {
				return fmt.Errorf("%s in there is %s's own MCP file", rel, t.Agent.Name)
			}
		}
	}
	return nil
}

// ProjectPath is a folder as typed on a command line (~, or relative to
// where magpie runs) made a full path, as AddProject takes it.
func ProjectPath(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("choose a project's folder")
	}
	return filepath.Abs(expand(dir))
}

// ProjectAt is the listed folder of the project dir is (ProjectPath's
// way, or the same folder through a link): "" for a folder that isn't one.
func ProjectAt(dir string) (string, error) {
	abs, err := ProjectPath(dir)
	if err != nil {
		return "", err
	}
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return "", err
	}
	if p := l.project(abs); p != nil {
		return p.Dir, nil
	}
	for _, p := range l.Projects {
		if realDir(p.Dir) == realDir(abs) {
			return p.Dir, nil
		}
	}
	return "", nil
}

// RemoveProject takes every skill magpie placed out of a project, and the
// project off the list; what's left, it couldn't take away and says why.
// keep takes the project off the list alone (#514: a project given a few
// skills or servers once, to keep them): everything magpie put in the
// folder — skills, servers in the agents' files, its lines in the
// .gitignore — stays as it is, the user's from then on.
func RemoveProject(dir string, keep bool) (*Result, error) {
	return change(func(l *Library) error {
		p := l.project(dir)
		if p == nil {
			return fmt.Errorf("no project %s", dir)
		}
		// the projects it shared its instructions with keep them
		l.leaveInstrWith(p)
		if keep {
			l.Projects = slices.DeleteFunc(l.Projects, func(x *Project) bool { return x == p })
			return nil
		}
		// a folder that's gone has nothing of magpie's on disk to take
		// back: the records of what it placed and wrote go with the
		// entry, as a skill's do when its folder is gone already (#3510).
		// A folder that couldn't be looked at (no permission, a drive
		// that answers with an error) isn't known to be gone: its records
		// stay, and the removal goes as before.
		if fi, err := os.Stat(p.Dir); errors.Is(err, os.ErrNotExist) || err == nil && !fi.IsDir() {
			// Claude Code's record of it isn't in the folder
			p.ServersOff = nil
			l.syncClaudeLocal(p, nil, func(string, error) {})
			l.Projects = slices.DeleteFunc(l.Projects, func(x *Project) bool { return x == p })
			return nil
		}
		p.Skills, p.Servers, p.ServersOff, p.SkillsOff, p.Subagents, p.InstrAgents, p.Plugins, p.ClaudePlugins, p.Hooks, p.Pi = nil, nil, nil, nil, nil, nil, nil, nil, nil, nil
		l.syncProject(p, &Result{})
		if !p.holds() && p.Claude == nil && !slices.ContainsFunc(p.Trees, (*Project).holds) {
			l.Projects = slices.DeleteFunc(l.Projects, func(x *Project) bool { return x == p })
		}
		return nil
	})
}

// ProjectSkill sets which agents get a library skill in a project; none
// takes it out of the project.
func ProjectSkill(dir, name string, agents []string) (*Result, error) {
	return ProjectSkills(dir, []string{name}, agents)
}

// ProjectSkills sets which agents get each of some library skills in a
// project, in one write: the skills a project's card picks from its menu
// (POM_JUMPING on X). The project's other skills stay as they are; none
// takes these out of it.
func ProjectSkills(dir string, names, agents []string) (*Result, error) {
	return change(func(l *Library) error {
		p := l.project(dir)
		if p == nil {
			return fmt.Errorf("no project %s", dir)
		}
		if len(names) == 0 {
			return fmt.Errorf("no skills given")
		}
		for _, name := range names {
			if l.skill(name) == nil {
				return fmt.Errorf("no skill called %s", name)
			}
		}
		var ids []string
		for _, id := range agents {
			if ProjectSkillsDir(id) == "" {
				return fmt.Errorf("magpie knows of no folder %s reads a project's skills from", id)
			}
			ids = set(ids, id, true)
		}
		for _, name := range names {
			if len(ids) == 0 {
				delete(p.Skills, name)
				continue
			}
			if p.Skills == nil {
				p.Skills = map[string][]string{}
			}
			p.Skills[name] = slices.Clone(ids)
		}
		return nil
	})
}

// ProjectCopy sets whether a project gets copies of its skills rather than
// links; those there are made again the other way.
func ProjectCopy(dir string, copy bool) (*Result, error) {
	return change(func(l *Library) error {
		p := l.project(dir)
		if p == nil {
			return fmt.Errorf("no project %s", dir)
		}
		p.Copy = copy
		return nil
	})
}

// ProjectMainOnly sets whether a project's set stays in its own checkout:
// on, the repository's other worktrees get none of it, and what magpie put
// in them is taken out; off, they follow the project again (#7252).
func ProjectMainOnly(dir string, on bool) (*Result, error) {
	return change(func(l *Library) error {
		p := l.project(dir)
		if p == nil {
			return fmt.Errorf("no project %s", dir)
		}
		p.MainOnly = on
		return nil
	})
}

// ProjectView is a project as the page shows it.
type ProjectView struct {
	Dir     string              `json:"dir"`
	Name    string              `json:"name"`
	Copy    bool                `json:"copy"`
	Skills  map[string][]string `json:"skills"`
	Placed  []string            `json:"placed"`
	Servers map[string][]string `json:"servers"`
	// Wrote are, by the project's file, the servers magpie wrote there
	Wrote map[string][]string `json:"wrote"`
	// ServersOff and SkillsOff are the Library's servers and skills
	// turned off in this project, each for the agents named
	ServersOff map[string][]string `json:"serversOff"`
	SkillsOff  map[string][]string `json:"skillsOff"`
	// Trees are the project's folder in the repository's other git
	// worktrees, which follow it
	Trees []string `json:"trees,omitempty"`
	// MainOnly: the other worktrees get none of the project's set
	MainOnly bool `json:"mainOnly,omitempty"`
	// Subagents are the library's subagents the project has, for the
	// agents named
	Subagents map[string][]string `json:"subagents"`
	// AgentFiles are the project's files magpie wrote for them
	AgentFiles []string `json:"agentFiles"`
	// Instr is the project's own instructions, InstrAgents the agents
	// they're for, InstrFiles the project's files magpie wrote them in
	Instr       string   `json:"instr"`
	InstrAgents []string `json:"instrAgents"`
	InstrFiles  []string `json:"instrFiles"`
	// InstrWith are the other projects that share its instructions
	InstrWith []string `json:"instrWith"`
	// Plugins are the library's plugins the project has, for the agents
	// named
	Plugins map[string][]string `json:"plugins"`
	// ClaudePlugins are the plugins Claude Code has installed that the
	// project turns on for itself
	ClaudePlugins []string `json:"claudePlugins"`
	// ClaudeNative are, by plugin, the ids Claude Code loads the project's
	// plugins under itself here: magpie doesn't give them to Claude Code
	// in the project. ClaudeTwice are those given to Claude Code
	// user-wide that it loads itself here alone, which run twice in the
	// project (claude_native_overlap.go)
	ClaudeNative map[string]string `json:"claudeNative,omitempty"`
	ClaudeTwice  map[string]string `json:"claudeTwice,omitempty"`
	// Pi are the Pi packages the project has by magpie (#7249)
	Pi []ProjectPiView `json:"pi"`
	// PiNotCarried are entries another build kept in the project's pi
	// that magpie has no place for (#7282)
	PiNotCarried []PiNotCarried `json:"piNotCarried,omitempty"`
	// Hooks are the library's hooks the project has on their own, for
	// the agents given
	Hooks map[string][]string `json:"hooks"`
	// Own are, by kind (skills, servers, hooks, subagents), what the
	// project's own files already give agents and magpie didn't place:
	// read-only (#7245)
	Own     map[string][]OwnResource `json:"own,omitempty"`
	Missing bool                     `json:"missing,omitempty"` // the folder is gone
	// DshRoot is where dsh reads project skills when this folder is below
	// that root, so the page can explain why its local skills don't reach it
	DshRoot string `json:"dshRoot,omitempty"`
	// Problems are, by skill ("" for the project's own), what couldn't be done
	Problems map[string]string `json:"problems,omitempty"`
}

func projectViews(l *Library, problems []Problem) []ProjectView {
	out := make([]ProjectView, len(l.Projects))
	userNatives := l.claudeNatives("")
	runBounded(len(l.Projects), syncWorkersFn(false), func(i int) {
		p := l.Projects[i]
		v := ProjectView{Dir: p.Dir, Name: filepath.Base(p.Dir), Copy: p.Copy, Skills: map[string][]string{}, Placed: append([]string{}, p.Placed...)}
		for k, a := range p.Skills {
			v.Skills[k] = append([]string{}, a...)
		}
		v.Servers, v.Wrote = map[string][]string{}, map[string][]string{}
		for k, a := range p.Servers {
			v.Servers[k] = append([]string{}, a...)
		}
		for k, a := range p.Wrote {
			v.Wrote[k] = append([]string{}, a...)
		}
		v.ServersOff, v.SkillsOff = map[string][]string{}, map[string][]string{}
		for k, a := range p.ServersOff {
			v.ServersOff[k] = append([]string{}, a...)
		}
		for k, a := range p.SkillsOff {
			v.SkillsOff[k] = append([]string{}, a...)
		}
		v.AgentFiles = []string{}
		for _, f := range p.AgentFiles {
			v.AgentFiles = append(v.AgentFiles, f.Path)
		}
		v.Instr, v.InstrAgents, v.InstrFiles = p.Instr, append([]string{}, p.InstrAgents...), []string{}
		for _, f := range p.InstrFiles {
			v.InstrFiles = append(v.InstrFiles, f.Path)
		}
		v.InstrWith = []string{}
		for _, q := range l.instrSharing(p) {
			v.InstrWith = append(v.InstrWith, q.Dir)
		}
		v.Subagents = map[string][]string{}
		for k, a := range p.Subagents {
			v.Subagents[k] = append([]string{}, a...)
		}
		v.Plugins = map[string][]string{}
		for k, a := range p.Plugins {
			v.Plugins[k] = append([]string{}, a...)
		}
		v.ClaudePlugins = append([]string{}, p.ClaudePlugins...)
		v.ClaudeNative, v.ClaudeTwice = l.projectClaudeOverlap(p, userNatives)
		v.Pi = append([]ProjectPiView{}, p.piViews()...)
		v.PiNotCarried = p.PiNotCarried
		v.Hooks = map[string][]string{}
		for k, a := range p.Hooks {
			v.Hooks[k] = append([]string{}, a...)
		}
		for _, t := range p.Trees {
			v.Trees = append(v.Trees, t.Dir)
		}
		v.MainOnly = p.MainOnly
		if fi, err := os.Stat(p.Dir); err != nil || !fi.IsDir() {
			v.Missing = true
		} else {
			v.Own = p.ownResources()
			l.ownInLibrary(p, v.Own["skills"])
			v.DshRoot = dshProjectRoot(p.Dir)
		}
		for _, x := range problems {
			if x.Agent == p.Dir {
				if v.Problems == nil {
					v.Problems = map[string]string{}
				}
				v.Problems[strings.TrimPrefix(x.What, "project:")] = x.Error
			}
		}
		out[i] = v
	})
	return out
}
