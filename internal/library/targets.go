package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/agentplug"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// Target is where one agent keeps each of the three: an empty path is
// something it has no user-wide place for.
type Target struct {
	Agent *agent.Agent
	// Instructions is the file the agent reads before every conversation;
	// Override, when it exists, is read instead of it (Codex's
	// AGENTS.override.md), which the page warns of.
	Instructions, Override string
	// Field, when it is set, says the instructions are not the file itself
	// but the string at this key path of the JSON file Instructions names
	// (WorkBuddy's personalization.customPrompt): instr_field.go.
	Field string
	// Former are files an older magpie wrote the agent's part into, which
	// the agent may still read: magpie's part there is taken out once the
	// agent's own file is written, if it is still as magpie wrote it
	// (instr_former.go).
	Former []string
	// Front, when it is set, is the front matter the agent needs at the
	// top of the instructions file before it reads the text after it as
	// instructions (Cursor's rule file: cursorFront); a file that has its
	// own keeps it.
	Front  string
	MCP    *mcpFile
	Skills string // the folder the agent finds skills in
	// SkillsAlso are agents whose skills this one reads as well, as
	// OpenCode reads Claude Code's.
	SkillsAlso []string
	// SameSkills are the other agents whose skills folder is this one's,
	// links followed, and SameMCP those whose MCP file is this one's
	// (twins): Antigravity's app and agy, both in ~/.gemini/config. A
	// skill or server given to one is the other's too, so the library
	// gives it to all or none (twins.go, ggbr on Discord).
	SameSkills []string
	SameMCP    []string
	// Covers are the agents plugins add that are this very client
	// (one_client.go): magpie-agent-trae's trae-local is TRAE CN. They
	// are no targets of their own; this one is given what they were, and
	// covered holds them as they would have been.
	Covers  []string
	covered []*Target
	// SharedBy are the detected host agents on the Agents page that read
	// this target's shared folder when this agent itself isn't installed
	// (e.g. copilot-jetbrains, vscode, vscode-insiders for copilot; cindy
	// for claude and codex). Hiding every host agent in SharedBy hides this
	// row in the Library too (#10798).
	SharedBy []string
	// MCPVia is the extension the agent reads its MCP servers through, for
	// one that has none of its own.
	MCPVia string
	// Note is what the page says of the agent's instructions file.
	Note string
	// Copy is an agent that gets a copy of each skill, made again when
	// the library's changes, rather than a link: one in a WSL distro whose
	// skills folder is on a Windows drive (wslStored), LiveAgent, one that
	// can't use a link (linkBlind: Antigravity, in WSL too), and on
	// Windows one that skips a junction (skipsJunctions).
	Copy bool
	// Store, for an agent in a WSL distro, is magpie's folder there
	// (wslStoreRel) holding one copy of each skill given to the distro's
	// agents, as magpie opens it: each agent gets a link the distro makes
	// to that copy, as it can't follow one to a Windows folder
	// (wsl_skills.go).
	Store string
	// Desktop are Claude Desktop's skills-plugin folders, one for each
	// account (desktop_skills.go): each gets a copy of the skills and their
	// entries in its manifest.json. Skills is the first one's skills.
	Desktop []string
	// OMB is OpenMausBot's data folder, whose imported-skills store
	// (Skills) takes a copy of each skill with its entry in the store's
	// index (openmausbot_skills.go).
	OMB string
	// Settings is Claude Code's settings.json, whose permissions.deny
	// leaves out the tools of a server turned off (mcp_tools_off.go)
	Settings string
	// Gone is an agent no longer installed here that still has what magpie
	// gave it (held): a sync only takes things out of it, as they are
	// unticked, and gives it nothing.
	Gone bool
	// left, for a Gone agent, are the kinds of what magpie gave it that
	// are still on disk where they were put (goneLeft): a kind whose place
	// the uninstall or the user took away has nothing to take out, so no
	// row lists the agent for it and a sync opens nothing of it
	left goneKinds
	// SharedToo is an agent that reads ~/.agents/skills besides its own
	// folder only from some version on (Pi, omp: sharedSince), with that
	// version here; the others that always do are in readsShared
	SharedToo bool
	// Profile says the instructions file is the user's profile to the
	// agent, not instructions alone (Alma's USER.md, Hermes's SOUL.md):
	// magpie adds its part after the user's, but never moves their lines out
	// (ImportInstructions), as the agent reads who its owner is there.
	Profile bool
	// Identity says the agent reads the file in place of an identity of
	// its own whenever it holds any text, and writes that identity into it
	// only while it is missing (Hermes's SOUL.md): magpie's part goes only
	// after text that is there already, never into a file of its own
	Identity bool
	// Unreached, for an agent in a WSL distro, is why its folder there
	// can't be opened (agent.WSLOpen): a link the distro couldn't
	// resolve. Nothing is written to it; each sync says so.
	Unreached error
}

// unreached says whether t's folder can't be opened, and, once in res,
// why.
func (r *Result) unreached(t *Target) bool {
	if t.Unreached == nil {
		return false
	}
	for _, p := range r.Problems {
		if p.Agent == t.Agent.ID && p.What == "wsl" {
			return true
		}
	}
	r.fail(t.Agent.ID, "wsl", t.Unreached)
	return true
}

func home() string { h, _ := os.UserHomeDir(); return h }

// grokDir is where Grok Build keeps its config.toml: $GROK_HOME, else ~/.grok
// (internal/agent/grok.go grokIn).
func grokDir() string {
	if d := appdir.Getenv("GROK_HOME"); d != "" {
		return d
	}
	return filepath.Join(home(), ".grok")
}

func claudeDir() string { return appdir.ClaudeDirIn(home()) }

// claudeJSON is where Claude Code keeps its user-wide MCP servers: beside
// its folder, or in it when CLAUDE_CONFIG_DIR moves it.
func claudeJSON() string {
	if d := appdir.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return filepath.Join(d, ".claude.json")
	}
	return filepath.Join(home(), ".claude.json")
}

// codebuddyMCP is the file CodeBuddy Code, its folder dir, reads its
// user-wide MCP servers from (see targetOf).
func codebuddyMCP(dir string) string {
	base := appdir.Getenv("CODEBUDDY_CONFIG_DIR")
	if base == "" {
		base = home()
	}
	return codebuddyMCPIn(dir, base)
}

// codebuddyMCPIn is codebuddyMCP with base as where .codebuddy.json is
// beside: a WSL distro's home for the CodeBuddy Code there.
func codebuddyMCPIn(dir, base string) string {
	all := []string{filepath.Join(dir, ".mcp.json"), filepath.Join(dir, "mcp.json"), filepath.Join(base, ".codebuddy.json")}
	for _, p := range all {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return all[0]
}

func codexDir() string { return appdir.CodexHomeIn(home()) }

// targetOf is where a known agent keeps them, or nil for one magpie can't
// give any of them to.
func targetOf(a *agent.Agent) *Target {
	if a.WSL != "" {
		return wslTargetOf(a)
	}
	h := home()
	t := &Target{Agent: a}
	if strings.HasPrefix(a.ID, "teleagent#") {
		// Each TeleAgent account reads its own AGENTS.md, OpenCode-shaped
		// MCP entries and skills beside TeleAgent.jsonc.
		d := filepath.Dir(a.Path)
		t.Instructions = filepath.Join(d, "AGENTS.md")
		t.MCP = &mcpFile{Path: a.Path, Format: fmtOpenCode}
		t.Skills = filepath.Join(d, "skills")
		return t
	}
	if strings.HasPrefix(a.ID, "omp#") {
		setOmpTarget(t, a)
		return t
	}
	if strings.HasPrefix(a.ID, "minimax-code#") {
		setMiniMaxTarget(t, a)
		return t
	}
	if strings.HasPrefix(a.ID, "hermes#") {
		// another Hermes profile (agent.hermesProfileAgents) is a Hermes
		// home of its own: its config.yaml holds its mcp_servers, and its
		// skills folder and identity file are beside it
		t.Instructions = filepath.Join(a.Dir, "SOUL.md")
		t.Profile, t.Identity = true, true
		t.MCP = &mcpFile{Path: a.Path, Format: fmtHermes}
		t.Skills = filepath.Join(a.Dir, "skills")
		return t
	}
	if strings.HasPrefix(a.ID, "claude#") {
		// another Claude Code config folder (agent.claudeDirAgents), the
		// isolated Desktop's Code tab's among them (xMopf7RF on X): Claude
		// Code run with CLAUDE_CONFIG_DIR there reads CLAUDE.md and skills
		// in it, and its MCP servers from the .claude.json in it; the
		// default ~/.claude's are in ~/.claude.json beside it
		t.Instructions = filepath.Join(a.Dir, "CLAUDE.md")
		t.Skills = filepath.Join(a.Dir, "skills")
		mcp := filepath.Join(a.Dir, ".claude.json")
		if filepath.Clean(a.Dir) == filepath.Join(h, ".claude") {
			mcp = filepath.Join(h, ".claude.json")
		}
		t.MCP = &mcpFile{Path: mcp, Format: fmtClaude}
		return t
	}
	if strings.HasPrefix(a.ID, "orca#") {
		// a bot made in Orca (agent.OrcaBots): its own skills are the
		// folders in skills in its home, which Orca links each agent it
		// runs there to as a whole, and it prunes nothing in it
		// (src/main/bots/skills/bot-own-skills.ts and
		// bot-own-skills-dir-link.ts, stablyai/orca 8baae637). Only a real
		// folder counts as one, never a link (ownSkillEntries there): a
		// linked skill would be missing for a bot on Pi, in its chats
		// without tools and in its settings, so it gets copies. Its
		// AGENTS.md, CLAUDE.md and bot.json are Orca's, written over by
		// it, and its tools are kept with their credentials apart: magpie
		// gives it neither instructions nor MCP servers
		t.Skills = filepath.Join(a.Dir, "skills")
		t.Copy = true
		return t
	}
	if n := a.SharedName(); n != a.Name {
		// the files are another app's too (the Cursor editor's ~/.cursor):
		// named for both, not for the CLI alone
		named := *a
		named.Name = n
		t.Agent = &named
	}
	switch a.ID {
	case "claude", "cc-haha":
		// cc-haha, a fork of Claude Code, reads Claude Code's own files
		// (its CLAUDE_CONFIG_DIR, else ~/.claude, and ~/.claude.json), so
		// the two are twins; Claude Code's settings.json is Claude Code's
		//
		// Orca's chat runs Claude Code on an account Orca manages with its
		// own CLAUDE_CONFIG_DIR, whose .claude.json Orca adds the user's
		// servers into on each launch but never takes one out of: the
		// servers go into those files too, so one taken out here is out of
		// Orca's chats as well (lx_78654 on Discord). Its skills folder is
		// a link to this one, its CLAUDE.md imports this one and its
		// settings.json follows this one (agent.OrcaClaudeConfigs)
		d := claudeDir()
		t.Instructions = filepath.Join(d, "CLAUDE.md")
		t.MCP = &mcpFile{Path: claudeJSON(), Format: fmtClaude, Also: agent.OrcaClaudeConfigs(h)}
		t.Skills = filepath.Join(d, "skills")
		if a.ID == "claude" {
			t.Settings = filepath.Join(d, "settings.json")
		}
	case "codex":
		d := codexDir()
		t.Instructions = filepath.Join(d, "AGENTS.md")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "config.toml"), Format: fmtCodex}
		t.Skills = filepath.Join(d, "skills")
	case "gemini":
		d := filepath.Join(h, ".gemini")
		t.Instructions = filepath.Join(d, "GEMINI.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "settings.json"), Format: fmtGemini}
		t.Skills = filepath.Join(d, "skills")
	case "agy", "antigravity":
		// Antigravity — the app and agy alike — reads its user-wide
		// customizations from ~/.gemini/config: mcp_config.json and skills
		// there (antigravity.google/docs/mcp, /skills; agy 1.2's `mcp add`
		// writes that file); agy 1.2 reads no mcp_config.json from the
		// IDE's older ~/.gemini/antigravity. Its global rules are
		// ~/.gemini/GEMINI.md, ~/.gemini/AGENTS.md and their config/
		// counterparts, every one of them read (antigravity.google/docs/
		// rules; agy 1.6.2's changelog: "global rules being added ... more
		// than once when ~/.gemini/GEMINI.md, ~/.gemini/AGENTS.md, or their
		// ~/.gemini/config/ counterparts are symlinks to the same file").
		// ~/.gemini/GEMINI.md is the one the app, agy, Antigravity IDE and
		// Gemini CLI all read, so magpie's part goes there, once for all of
		// them: in config/GEMINI.md, where magpie wrote it before, it was
		// read twice beside Gemini CLI's (MEGA_COOKING on X).
		d := filepath.Join(h, ".gemini", "config")
		t.Instructions = filepath.Join(h, ".gemini", "GEMINI.md")
		t.Former = []string{filepath.Join(d, "GEMINI.md")}
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp_config.json"), Format: fmtAntigravity}
		t.Skills = filepath.Join(d, "skills")
		t.Copy = skipsLinks(a.ID)
		t.SharedToo = since(agyVersion(a), agySharedSince[a.ID])
	case "opencode", "deveco":
		// DevEco Code is OpenCode's fork and reads as it does: AGENTS.md
		// in its config folder, else Claude Code's CLAUDE.md, skills there
		// and under ~/.claude and ~/.agents (packages/opencode/src/session
		// /instruction.ts, skill/index.ts)
		d := filepath.Dir(a.Path)
		t.Instructions = filepath.Join(d, "AGENTS.md")
		t.Note = "opencode-claude"
		t.MCP = &mcpFile{Path: a.Path, Format: fmtOpenCode}
		t.Skills = filepath.Join(d, "skills")
		t.SkillsAlso = []string{"claude"}
	case "mimocode":
		// MiMo Code is OpenCode's config shape; it reads Claude Code's
		// CLAUDE.md but its own skills only (a flag opens .claude's), so the
		// shared skills go into its own folder, not Claude Code's.
		d := filepath.Dir(a.Path)
		t.Instructions = filepath.Join(d, "AGENTS.md")
		t.MCP = &mcpFile{Path: a.Path, Format: fmtOpenCode}
		t.Skills = filepath.Join(d, "skills")
	case "pi":
		// PI_CODING_AGENT_DIR's, else ~/.pi/agent (agent.piDir). Pi reads
		// AGENTS.override.md there when it is there, else the first there
		// is of AGENTS.md, AGENTS.MD, CLAUDE.md and CLAUDE.MD
		// (loadContextFileFromDir in dist/core/resource-loader.js,
		// @earendil-works/pi-coding-agent 1.2.0; the older
		// @mariozechner/pi-coding-agent has the same order without the
		// override), so a CLAUDE.md of the user's own is the one to edit
		d := a.Dir
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		// Pi 0.99 reads MCP servers itself, from its mcp.json; before it,
		// and while an MCP extension replaces its own (pi-mcp-adapter,
		// pi-mcp-extension), each extension reads its own file (pimcp.go)
		v := piVersion(a)
		t.MCP, t.MCPVia = piMCP(h, d, v, piGlobalRoots())
		t.Skills = filepath.Join(d, "skills")
		t.SharedToo = since(v, piSharedSince)
	case "dsh":
		// DeepSeek Harness reads $DSH_HOME/AGENTS.md and $DSH_HOME/skills;
		// its MCP servers are @deepseek-ai/dsh-mcp-client rows its patch
		// lists insert, every profile's
		d := a.Dir
		if agent.DshAppHome(d) {
			// DSH_HOME names DS Bot's folder (#5624): what is there is
			// DS Bot's, given to it by its own target
			return nil
		}
		t.Instructions = filepath.Join(d, "AGENTS.md")
		files := agent.DshPatchFiles(d)
		t.MCP = &mcpFile{Path: files[0], Also: files[1:], Format: fmtDsh}
		t.Skills = filepath.Join(d, "skills")
	case "ds-bot", "dsh-desktop":
		// DS Bot and DataElement's DSH Desktop each run their own DSH on
		// their own data folder as DSH_HOME (agent.dsbotHome,
		// agent.dshDesktopHome), with dsh-base's plugins:
		// dsh-agent-instructions reads AGENTS.md there,
		// dsh-skill-filesystem its skills (and ~/.agents/skills), and
		// dsh-mcp-client takes the rows the profiles' patch lists insert,
		// as dsh's. Its folder unknown, there is nothing to give it
		d := a.Dir
		if d == "" {
			return nil
		}
		t.Instructions = filepath.Join(d, "AGENTS.md")
		files := agent.DshPatchFiles(d)
		t.MCP = &mcpFile{Path: files[0], Also: files[1:], Format: fmtDsh}
		t.Skills = filepath.Join(d, "skills")
	case "omp":
		// ~/.omp/agent, or where omp's variables move it (agent.ompDir)
		setOmpTarget(t, a)
	case "omo":
		// OmO's engine (senpi, a fork of Pi) reads its agent folder's
		// AGENTS.md, skills and mcp.json — mcpServers in the shape Pi 0.99's
		// own has (command/args/env, url/headers), any other key refusing
		// the whole file (docs/mcp.md, config-schema.js). Its instructions
		// are found as Pi's are: AGENTS.override.md, else the first there
		// is of AGENTS.md, AGENTS.MD, CLAUDE.md and CLAUDE.MD
		// (loadContextFileFromDir, @code-yeongyu/senpi 2026.10.12)
		d := a.Dir
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtPiNative, Call: &omoCallKey}
		t.Skills = filepath.Join(d, "skills")
	case "mu":
		// mu is Pi 1.4.0 (packages/coding-agent, qybaihe/mu b71cd18) on
		// its own agent folder (agent.muDir): Pi's AGENTS.override.md, else
		// the first there is of AGENTS.md, AGENTS.MD, CLAUDE.md and
		// CLAUDE.MD, its mcp.json (Pi's own MCP servers) and its skills
		d := a.Dir
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtPiNative}
		t.Skills = filepath.Join(d, "skills")
	case "feynman":
		// Feynman runs its bundled Pi 1.7.0 on its own agent folder
		// (agent.feynmanDir; Companion-Inc/feynman src/pi/runtime.ts).
		// Its --system-prompt replaces Pi's preamble only: Pi still adds
		// AGENTS.override.md, else the first there is of AGENTS.md,
		// AGENTS.MD, CLAUDE.md and CLAUDE.MD (dist/core/resource-loader.js,
		// system-prompt.js), and reads its mcp.json (extensions/mcp/
		// config.js) and its skills
		d := a.Dir
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtPiNative}
		t.Skills = filepath.Join(d, "skills")
	case "goose":
		t.Instructions = filepath.Join(filepath.Dir(a.Path), ".goosehints")
		t.MCP = &mcpFile{Path: a.Path, Format: fmtGoose}
		// Goose finds skills in ~/.agents/skills first, its docs say
		t.Skills = sharedSkillsDir()
	case "cursor":
		// Cursor keeps the user's own rules in its settings (Customize ›
		// Rules), in no file. Its agent, the CLI's and the editor's alike
		// (loadRulesFromDirAndAncestors in cursor-agent 2026.11.05 and
		// Cursor 3.12.6's agent-exec), reads .cursor/rules/**/*.mdc in the
		// project and in every folder above it, the home folder too, so an
		// always-applied rule in ~/.cursor/rules reaches every project in
		// the home folder, and none outside it (WaiooT on X; a real
		// cursor-agent run in a sandbox HOME sent it for ~/proj and not
		// for /other/proj). magpie's is a file of its own there: the
		// user's rules beside it are never opened.
		d := filepath.Join(h, ".cursor")
		t.Instructions = filepath.Join(d, "rules", "magpie.mdc")
		t.Front = cursorFront
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtCursor}
		t.Skills = filepath.Join(d, "skills")
	case "copilot":
		d := appdir.Getenv("COPILOT_HOME")
		if d == "" {
			d = filepath.Join(h, ".copilot")
		}
		t.Instructions = filepath.Join(d, "copilot-instructions.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp-config.json"), Format: fmtCopilot}
		t.Skills = filepath.Join(d, "skills")
	case "crush":
		// Crush reads CRUSH.md from its config folder, ~/.config/crush on
		// Windows too since Crush 0.14; the crush.json magpie edits there is
		// %LOCALAPPDATA%\crush's, where Crush keeps its own picks and reads
		// skills but no CRUSH.md
		cfg := appdir.Getenv("XDG_CONFIG_HOME")
		if cfg == "" {
			cfg = filepath.Join(h, ".config")
		}
		t.Instructions = filepath.Join(cfg, "crush", "CRUSH.md")
		t.MCP = &mcpFile{Path: a.Path, Format: fmtCrush}
		t.Skills = filepath.Join(filepath.Dir(a.Path), "skills")
		t.SkillsAlso = []string{"claude"}
		t.Copy = skipsJunctions(a.ID)
	case "zcode":
		// ZCode's own servers are its cli/config.json's mcp.servers (the
		// app's MCP settings write there); AGENTS.md and skills beside it
		// under the home ZCode reads, HOME first on Windows too
		d := filepath.Join(appdir.ZCodeHome(h), ".zcode")
		t.Instructions = filepath.Join(d, "AGENTS.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "cli", "config.json"), Format: fmtZCode}
		t.Skills = filepath.Join(d, "skills")
	case "kimi":
		// Kimi Code reads one user-wide folder of each kind, the first there
		// is: ~/.kimi/skills, ~/.claude/skills, ~/.codex/skills — so one of
		// its own would hide Claude Code's from it — and ~/.config/agents/
		// skills, ~/.agents/skills (kimi_cli/skill), wherever KIMI_SHARE_DIR
		// is; before its 1.x brand/generic split, only the first of all five.
		// The new Kimi Code (2.x) reads its own folder of skills
		// ($KIMI_CODE_HOME/skills, else ~/.kimi-code/skills, docs/
		// customization/skills.md "Skill Locations") and ~/.agents/skills:
		// its skills go into its own, for one in the shared folder reaches
		// every reader of it whatever the library ticks (#4379).
		//
		// Its MCP servers are the mcp.json in its folder, which the old
		// kimi-cli (fastmcp's MCPConfig) and the new Kimi Code read alike.
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtKimi}
		if _, legacy := agent.KimiDir(h); !legacy {
			// the new Kimi Code reads AGENTS.md in its folder ($KIMI_CODE_HOME,
			// else ~/.kimi-code) before every conversation; kimi-cli reads no
			// user-wide one (loadAgentsMdForRoots in packages/agent-core-v2/
			// src/agent/profile/context.ts, MoonshotAI/kimi-code afd95f64)
			t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
			t.Skills = filepath.Join(a.Dir, "skills")
		} else if d := filepath.Join(h, ".config", "agents", "skills"); isDir(d) {
			t.Skills = d
		} else {
			t.Skills = sharedSkillsDir()
		}
	case "alma":
		// Alma reads personal skills from ~/.config/alma/skills, on every
		// system (its home, not its data folder), and Claude Code's, Codex's
		// and ~/.agents/skills besides (its skills service, #824). Its MCP
		// servers are ~/.config/alma/mcp.json's mcpServers, read as Alma
		// starts and when its MCP settings refresh (0.4.164's
		// out/main/index.js, #1292). Its main chat puts ~/.config/alma/
		// USER.md, on every system, in its system prompt as its owner's
		// profile ("name, preferences, habits"), unless the thread's
		// workspace has a USER.md of its own (0.4.164's out/main/index.js,
		// #2315): magpie's part goes after what the user has there. The
		// file's YAML front matter is where Alma's Telegram and Discord
		// bots read who the owner is, so it is a Profile: the user's own
		// lines are never moved out of it
		t.Instructions = filepath.Join(h, ".config", "alma", "USER.md")
		t.Profile = true
		t.Skills = filepath.Join(h, ".config", "alma", "skills")
		t.MCP = &mcpFile{Path: filepath.Join(h, ".config", "alma", "mcp.json"), Format: fmtAlma}
		t.SkillsAlso = []string{"claude", "codex"}
	case "cindy":
		// Cindy keeps its user-wide skills in ~/.agents/skills. Its Codex
		// runs with CODEX_HOME at codex-home in its data folder
		// (getDesktopCodexHome, getAuthEnv in Cindy 0.1.94's app.asar),
		// and copies only plugin entries into that config.toml from
		// ~/.codex's, so Codex's servers never reached a Codex session in
		// Cindy (sunset on Discord): its [mcp_servers] there are its own.
		// Cindy's own block in it (cindy-remote-mcp) is written only into
		// remote hosts' configs. Its Claude Code reads the user's
		// ~/.claude.json, Claude Code's own; a ChatGPT account added in
		// Cindy runs Codex in a home of its own (codex-accounts), not given.
		t.Skills = sharedSkillsDir()
		// Cindy's Pi, its default runtime, puts Pi's own user-wide
		// instructions in every chat's system prompt: the first there is of
		// AGENTS.override.md, AGENTS.md, AGENTS.MD, CLAUDE.md and CLAUDE.MD
		// in PI_CODING_AGENT_DIR, else ~/.pi/agent (readPiGlobalContext in
		// maker-core's agents/pi/global-context.ts, resolvePiGlobalContextHome
		// in apps/desktop's maker-host/pi-host.ts, Cindy 0.1.146; the same in
		// 0.1.94's app.asar), not pi-agent-home, which is only its Pi's
		// state. That is native Pi's file, so it is shared with the pi
		// target (instrOwner writes it once) and an AGENTS.override.md of
		// the user's is read instead, as Pi does (T_t__biu on X, #7854).
		// Cindy's Codex reads codex-home/AGENTS.md, but that is a copy Cindy
		// makes of ~/.codex/AGENTS.md and writes over whenever the two
		// differ (codexGlobalRulesPaths, maker-host/codex-global-rules.ts):
		// it reaches magpie's part through the codex target's file. Its
		// Claude Code reads ~/.claude's CLAUDE.md (settingSources "user"),
		// the claude target's. Teammate chats (an isolated bot profile)
		// read none of these.
		pd := agent.PiDir(h)
		t.Instructions = firstThere(pd, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(pd, "AGENTS.override.md")
		if a.Dir != "" {
			t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "codex-home", "config.toml"), Format: fmtCodex}
			// Cindy's Pi gets no file: each session runs with
			// PI_CODING_AGENT_DIR at a folder of its own,
			// pi-agent-home/run-tmp/<random hex>, made and removed by
			// Cindy, and with --no-extensions unless the user installed a
			// Pi package (startSession in maker-core's agents/pi/index.ts,
			// Cindy 0.1.148). Its bundled Pi is 0.84.4, older than 0.99,
			// the first to read mcp.json itself (pimcp.go). Its MCP servers
			// come only from Cindy's cindy-bridge extension, given them in
			// CINDY_PI_MCP_BRIDGE from Cindy's own database
			// (custom_mcp_servers), which magpie never writes.
			// pi-agent-home/mcp.json, written from v0.1.4777, was read by
			// nothing (cindyLeftovers takes magpie's servers out of it).
		}
	case "craft-agents":
		// Craft Agents reads user-wide skills from ~/.agents/skills
		// (skills/storage.ts, GLOBAL_AGENT_SKILLS_DIR) beside its
		// workspaces' own. Its MCP servers are sources of a workspace,
		// which magpie doesn't write.
		t.Skills = sharedSkillsDir()
	case "tuanjie-cowork":
		// Tuanjie Cowork counts ~/.agents/skills as the user's skills beside
		// Codely's own ~/.codely-cli/skills (its core's skill scan, scope
		// "user-alias", 2.1.6-stable). Its MCP servers are Codely's settings,
		// which magpie doesn't write for it.
		t.Skills = sharedSkillsDir()
	case "openbot":
		// OpenBot reads skills only from ~/.agents/skills (home-skills.ts,
		// HOME_SKILL_FOLDER). Its MCP servers are rows in its SQLite
		// database (McpServerStore), which magpie doesn't write.
		t.Skills = sharedSkillsDir()
	case "dim":
		// Dim reads the user's skills from ~/.agents/skills and a project's
		// from <cwd>/.agents/skills (dim-agent-capabilities' skills
		// catalog: SKILLS_DIR under the platform's home, $HOME or
		// %USERPROFILE%, and under the folder it runs in; arcships/dim
		// c68dad5). Its user-wide instructions are AGENTS.md in that same
		// home, "# User instructions (~/AGENTS.md)" (read_instructions in
		// dim-agent-capabilities' prompt_sources.rs; the string is in
		// dimcode-darwin-arm64 0.1.0-alpha.29's binary; lml on Discord).
		// Dim's MCP servers aren't given, and nothing here touches its
		// sign-in or its requests.
		t.Instructions = filepath.Join(h, "AGENTS.md")
		t.Skills = sharedSkillsDir()
	case "hermes":
		// Hermes Agent reads mcp_servers from $HERMES_HOME/config.yaml, the
		// file magpie sets its model in too (tools/mcp_tool.py), and skills
		// from $HERMES_HOME/skills. Its identity slot reads SOUL.md there,
		// in place of its built-in identity (agent/prompt_builder.py,
		// load_soul_md), which it seeds into a missing SOUL.md on its first
		// run (hermes_cli/config.py, _ensure_default_soul_md; #7551)
		t.Instructions = filepath.Join(a.Dir, "SOUL.md")
		t.Profile, t.Identity = true, true
		t.MCP = &mcpFile{Path: a.Path, Format: fmtHermes}
		t.Skills = filepath.Join(a.Dir, "skills")
	case "minimax-code":
		setMiniMaxTarget(t, a)
	case "devin":
		// Devin reads its user-wide MCP servers from mcp_config.json
		// beside its config.json (devin mcp add --scope user)
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp_config.json"), Format: fmtDevin}
		t.Skills = filepath.Join(a.Dir, "skills")
		// and its global rules from AGENTS.md there, else the singular
		// AGENT.md it also reads, at the start of every session (Rules &
		// AGENTS.md → Global Rules in the docs Devin CLI 3000.11.92 ships,
		// share/devin/docs/extensibility/rules.mdx, #3151)
		t.Instructions = firstThere(a.Dir, "AGENTS.md", "AGENT.md")
	case "grok":
		// Grok Build reads [mcp_servers.<name>] from its config.toml, as
		// `grok mcp add` writes them; its user-wide instructions are
		// $GROK_HOME/AGENTS.md, loaded before a project's own
		t.MCP = &mcpFile{Path: a.Path, Format: fmtGrok}
		t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
		t.Skills = filepath.Join(a.Dir, "skills")
	case "kigi":
		// Kigi, a fork of Grok Build, reads the same [mcp_servers.<name>]
		// tables from its config.toml, AGENTS.md from its home
		// ($KIGI_SHARE_DIR, else ~/.kigi; prompt/agents_md.rs) and skills
		// from skills there and in ~/.agents (prompt/skills.rs)
		t.MCP = &mcpFile{Path: a.Path, Format: fmtGrok}
		t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
		t.Skills = filepath.Join(a.Dir, "skills")
	case "grok-app":
		// Independent mode (Use on a custom provider) starts the CLI with
		// GROK_HOME at agent-home, beside config.toml (grok-app's
		// providers.md). Shared mode keeps ~/.grok, which is Grok Build's
		// row. Skills there are read as well as ~/.agents/skills.
		home := filepath.Dir(a.Path)
		t.MCP = &mcpFile{Path: a.Path, Format: fmtGrok}
		t.Instructions = filepath.Join(home, "AGENTS.md")
		t.Skills = filepath.Join(home, "skills")
	case "droid":
		// Droid's user-wide servers are ~/.factory/mcp.json's mcpServers,
		// type stdio, http or sse as Claude Code's (docs.factory.ai/cli/
		// configuration/mcp); its personal instructions are ~/.factory/
		// AGENTS.md, which project files override (cli/configuration/agents-md)
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtClaude, NoCmdRefs: true}
		t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
		t.Skills = filepath.Join(a.Dir, "skills")
	case "qoder", "qoder-cn":
		// Qoder's user-wide servers are its settings.json's mcpServers
		// (docs.qoder.com/cli/mcp-reference), beside magpie's provider
		t.MCP = &mcpFile{Path: a.Path, Format: fmtOmp}
		t.Skills = filepath.Join(a.Dir, "skills")
		// and AGENTS.md in its folder before every conversation, which its
		// settings' context.fileName renames as Qwen Code's does
		// (discoverMemoryPaths, @qoder-ai/qodercli 1.1.69's bundle)
		t.Instructions = filepath.Join(a.Dir, contextFile(a.Path, "AGENTS.md"))
	case "cline":
		// Cline's CLI reads its MCP servers from settings/
		// cline_mcp_settings.json beside providers.json, or
		// $CLINE_MCP_SETTINGS_PATH (@cline/shared's storage)
		p := appdir.Getenv("CLINE_MCP_SETTINGS_PATH")
		if p == "" {
			p = filepath.Join(filepath.Dir(a.Path), "cline_mcp_settings.json")
		}
		t.MCP = &mcpFile{Path: p, Format: fmtCline}
		t.Skills = filepath.Join(a.Dir, "skills")
	case "commandcode":
		// Command Code reads ~/.commandcode/mcp.json (getUserMcpConfigPath)
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtCommandCode}
		t.Skills = filepath.Join(a.Dir, "skills")
		// and ~/.commandcode/AGENTS.md before every conversation
		// (getUserMemoryPath, command-code 1.81.0's dist/cli.mjs)
		t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
	case "workbuddy", "workbuddy-ai":
		// WorkBuddy's own servers are mcp.json in its folder (WorkBuddy
		// AI's, ~/.workbuddy-ai, for the international build)
		// ($WORKBUDDY_CONFIG_DIR, else ~/.workbuddy: ConnectorService's
		// customMcpConfigPath in 5.5.6's app.asar), mcpServers as Claude
		// Code's, which its CodeBuddy engine runs (type stdio, http or sse).
		// WorkBuddy connects one only once it is trusted there: a server
		// mcp-approvals.json has no approval for (its command, args and env
		// names, or its URL's origin) is listed as needing approval until it
		// is switched on in WorkBuddy, which magpie leaves to the user
		// (#1266). Its skills are in skills/ there.
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtClaude, NoCallKey: true}
		t.Skills = filepath.Join(a.Dir, "skills")
		// Its instructions are the Custom Instructions of its
		// Personalization settings: personalization.customPrompt in
		// app/app-config.json, which the app reads each time it builds a
		// conversation's prompt (PersonalizationCollector, trimmed, in
		// 5.5.6's app.asar; WorkBuddy AI's has the same, its folder
		// the CONFIG_DIR). The rest of that file is the app's own
		t.Instructions = filepath.Join(a.Dir, "app", "app-config.json")
		t.Field = "personalization.customPrompt"
	case "codebuddy":
		// CodeBuddy Code's user-wide servers are in the first of
		// .mcp.json, mcp.json (in its folder) and .codebuddy.json (beside
		// it, or in $CODEBUDDY_CONFIG_DIR) that is there, else the first,
		// as it reads them and `codebuddy mcp add -s user` writes them
		// (PathUtils.resolveMcpFilePath, @tencent-ai/codebuddy-code
		// 2.162.0); mcpServers as Claude Code's, and no approval for a
		// user's server (isAllowed asks only of a project's). Its skills
		// are in skills/ in its folder (getHomeSkillsDir) (#1266).
		t.MCP = &mcpFile{Path: codebuddyMCP(a.Dir), Format: fmtClaude, NoCallKey: true}
		t.Skills = filepath.Join(a.Dir, "skills")
		// Its user-wide instructions are CODEBUDDY.md in its folder, else
		// CODEBUDDY.mdc there (MemoryLoader.loadUserMemories, 2.164.0)
		t.Instructions = firstThere(a.Dir, "CODEBUDDY.md", "CODEBUDDY.mdc")
	case "hanako", "fx":
		// a skills folder in the agent's own: Hanako's $HANA_HOME, fx's
		// ~/.fx — each said by its docs or source. No MCP servers for
		// OpenHanako: it runs one only once switched on for each agent and
		// tool.
		t.Skills = filepath.Join(a.Dir, "skills")
		if a.ID == "fx" {
			// fx reads ~/.fx/AGENTS.md before a project's own
			// (src/builtins/context.zig, vercel-labs/fx c3b4b926)
			t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
			// and its MCP servers from ~/.fx/mcp.json (fx.go), from the
			// fx that leaves out an entry it can't read instead of all of
			// them (frankittee on Discord)
			if since(fxVersionOf(a), fxMCPSince) {
				p := filepath.Join(a.Dir, "mcp.json")
				t.MCP = &mcpFile{Path: p, Format: fmtFx, Key: fxMCPKey(p)}
			}
		}
	case "prime-agent":
		// Prime Agent reads the first there is of AGENTS.md, AGENTS.MD,
		// CLAUDE.md and CLAUDE.MD in its agent folder
		// ($PRIME_AGENT_CODING_AGENT_DIR, else ~/.prime/agent)
		// (CONTEXT_FILE_CANDIDATES in crates/pa-core/src/resources/mod.rs,
		// prime-agent d592d5e7). Its skills are in skills/ there and in
		// ~/.agents/skills, a link to a skill's folder followed
		// (auto.rs in crates/pa-core/src/packages/resolve, skills/loader.rs,
		// PrimeIntellect-ai/prime-agent a601aa6a)
		t.Instructions = firstThere(a.Dir, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Skills = filepath.Join(a.Dir, "skills")
	case "stepcode":
		// StepCode reads AGENTS.override.md in its agent folder
		// ($STEP_CODING_AGENT_DIR, else agent/ in its config folder) when
		// it is there, else the first there is of AGENTS.md, AGENTS.MD,
		// CLAUDE.md and CLAUDE.MD (resolveStepAgentDir in step/
		// environment.ts, loadContextFileFromDir in core/resource-loader.ts,
		// stepfun-ai/Step-Code 3ba89e0c)
		d := strings.TrimSpace(appdir.Getenv("STEP_CODING_AGENT_DIR"))
		if !filepath.IsAbs(d) {
			d = filepath.Join(a.Dir, "agent")
		}
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		// its skills are in skills/ there, ~/.stepcode/skills,
		// ~/.agents/skills and ~/.claude/skills, a linked folder followed
		// and one reached twice loaded once (docs/skills.md "Locations",
		// stepfun-ai/Step-Code e1f1f19b)
		t.Skills = filepath.Join(d, "skills")
	case "jcode":
		// jcode's own user-wide file is prompt-overlay.md in its folder
		// ($JCODE_HOME, else ~/.jcode), added to every conversation's
		// prompt; the AGENTS.md it also reads is the one in the home folder
		// itself, which isn't jcode's (load_prompt_overlay_files_from_dir in
		// crates/jcode-base/src/prompt.rs, jcode_dir in crates/jcode-storage,
		// 1jehuang/jcode 0d240f1d)
		t.Instructions = filepath.Join(a.Dir, "prompt-overlay.md")
		// its own skills are in skills/ there, a link to a skill's folder
		// followed; it reads ~/.agents/skills too, but $JCODE_HOME/external's
		// in its place once JCODE_HOME is set, so it isn't one of
		// readsShared (load_global and load_from_dir in
		// crates/jcode-base/src/skill.rs, 1jehuang/jcode df6a9ae9)
		t.Skills = filepath.Join(a.Dir, "skills")
		// its own skills are in skills/ there, a link to a skill's folder
		// followed; it reads ~/.agents/skills too, but $JCODE_HOME/external's
		// in its place once JCODE_HOME is set, so it isn't one of
		// readsShared (load_global and load_from_dir in
		// crates/jcode-base/src/skill.rs, 1jehuang/jcode df6a9ae9)
		t.Skills = filepath.Join(a.Dir, "skills")
	case "vibe":
		// Mistral Vibe reads $VIBE_HOME/AGENTS.md (else ~/.vibe/AGENTS.md)
		// into its system prompt as the user-level instructions, and loads
		// a skill from $VIBE_HOME/skills/<name>/SKILL.md, beside the
		// ~/.agents/skills it also reads (vibe/core/system_prompt.py,
		// vibe/core/config/harness_files/_paths.py, mistralai/mistral-vibe
		// 3.1.2). Its MCP servers are [[mcp_servers]] entries in
		// config.toml, a shape the library doesn't write.
		t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
		t.Skills = filepath.Join(a.Dir, "skills")
	case "bub":
		// Bub reads a project's skills from <cwd>/.agents/skills and the
		// user's from ~/.agents/skills, before its built-in ones
		// (bub/skills.py, iter_skill_roots). Its MCP servers are
		// mcp.json's mcpServers in its folder ($BUB_HOME, else ~/.bub),
		// fastmcp's MCPConfig shape (url and transport, or command, args
		// and env), read by the bub-mcp plugin (bub-contrib packages/
		// bub-mcp, MCPSettings.config_path). It has no user-wide
		// instructions file: AGENTS.md is read in the workspace only
		// (bub/builtin/hook_impl.py).
		t.Skills = sharedSkillsDir()
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtKimi}
	case "atomcode":
		// AtomCode reads ~/.atomcode/ATOMCODE.md before every conversation
		// (its ATOMCODE.md, beside AGENTS.md and CLAUDE.md), its MCP servers
		// from mcp.json in its folder (`atomcode mcp add --global`, the same
		// mcpServers as omp's) and its skills from skills/ there
		t.Instructions = filepath.Join(a.Dir, "ATOMCODE.md")
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtOmp, Call: &atomCallKey}
		t.Skills = filepath.Join(a.Dir, "skills")
	case "qwen":
		// Qwen Code reads QWEN.md (and AGENTS.md) in its global folder,
		// $QWEN_HOME else ~/.qwen, before every conversation; its settings'
		// context.fileName renames them, the first name being the one it
		// writes itself (getGlobalQwenDir in packages/core/src/config/
		// storage.ts, getMemoryFilePaths in memory/memoryDiscovery.ts,
		// getCurrentMemoryFilename in utils/memory-constants.ts,
		// QwenLM/qwen-code c5098a27). Its MCP servers are mcpServers in
		// the same folder's settings.json (fmtQwen), and its skills are
		// skills/ there in every version (getSkillsBaseDirs in packages/
		// core/src/skills/skill-manager.ts, 0011d3aa; createUserResourcePaths
		// in packages/resource/src/resource/paths/resourcePaths.ts,
		// v1.0.0-preview.2). 0.29 reads ~/.agents/skills too, 1.0 only once
		// a setting turns it on, so it isn't one of readsShared. Andykpa's
		// qwen-mcp plugin (magpie-community/plugins#1686) found both missing
		t.Instructions = filepath.Join(a.Dir, contextFile(a.Path, "QWEN.md"))
		t.MCP = &mcpFile{Path: a.Path, Format: fmtQwen}
		t.Skills = filepath.Join(a.Dir, "skills")
	case "reasonix":
		// Reasonix reads every one there is of REASONIX.md, AGENTS.md and
		// CLAUDE.md in its state folder; REASONIX.md is its own
		// (DocumentNames in internal/state/instruction/resolver.go,
		// MemoryUserDir in internal/contract/config/paths.go, esengine/
		// DeepSeek-Reasonix d460758e)
		t.Instructions = filepath.Join(reasonixState(a), "REASONIX.md")
		// its skills are in skills/ in its home folder (a.Dir: REASONIX_HOME,
		// else %APPDATA%\reasonix on Windows, ~/.reasonix elsewhere), not
		// the state folder, a link followed; ~/.agents/skills only while
		// REASONIX_HOME isn't set, so it isn't one of readsShared
		// (internal/ext/skill/skill.go, esengine/DeepSeek-Reasonix cd20bb50)
		t.Skills = filepath.Join(a.Dir, "skills")
	case "paimon":
		// Paimon reads skills from ~/.agents/skills and skills/ in its config
		// folder (a.Dir: $PAIMON_CONFIG_HOME, else ~/.config/paimon), a
		// linked folder followed (default_skill_dirs in paimon/skills.py,
		// aisk/paimon 79f708f3)
		t.Skills = filepath.Join(a.Dir, "skills")
	case "astrbot":
		// AstrBot's skills are in skills/ in its data folder (a.Dir:
		// <root>/data), each one there switched on unless turned off, a
		// linked folder followed (astrbot/core/skills/skill_manager.py,
		// astrbot_path.py, AstrBotDevs/AstrBot 4.30.5)
		t.Skills = filepath.Join(a.Dir, "skills")
	case "zed":
		// Zed reads its MCP servers from context_servers in the settings.json
		// magpie sets its model in (~/.config/zed, $XDG_CONFIG_HOME/zed,
		// %APPDATA%\Zed or $MAGPIE_ZED_CONFIG_DIR: agent.zed), and reloads
		// the file as it changes (crates/settings_content/src/project.rs
		// ProjectSettingsContent.context_servers, zed-industries/zed
		// 2c99f547; lc on Discord). Its agent reads skills from
		// ~/.agents/skills alone, the home folder's on every system
		// (%USERPROFILE% on Windows), never one in its own folder, and
		// follows a link to a skill's folder (global_skills_dir in
		// crates/agent_skills/agent_skills.rs, docs/src/ai/skills.md
		// "Where Skills Live", zed-industries/zed v1.33.0; xvusrmqj on X:
		// Zed was in no skill's picker)
		t.MCP = &mcpFile{Path: a.Path, Format: fmtZed}
		t.Skills = sharedSkillsDir()
	case "oi":
		// oi reads AGENTS.md in its config folder ($XDG_CONFIG_HOME/oi,
		// else ~/.config/oi: agent.oi's Dir) before the workspace's
		// (src/agent.zig), skills from ~/.agents/skills and its folder's
		// skills, a later one of the same name over an earlier
		// (src/skills.zig), and its servers from mcp.json there (oi.go;
		// egoist/oi 83bb6e91, docs/prompts.md, docs/mcp.md)
		d := a.Dir
		t.Instructions = filepath.Join(d, "AGENTS.md")
		p := filepath.Join(d, "mcp.json")
		t.MCP = &mcpFile{Path: p, Format: fmtOi, Key: oiMCPKey(p)}
		t.Skills = filepath.Join(d, "skills")
	case "kiro-cli":
		// Kiro CLI — and the Kiro IDE, which reads the same files — finds
		// its global skills in ~/.kiro/skills, its user-wide MCP servers
		// in ~/.kiro/settings/mcp.json, mcpServers of command/args/env or
		// url/headers that hot-reloads, and ~/.kiro/steering/AGENTS.md of
		// its global steering, always included (kiro.dev/docs/skills,
		// /docs/mcp/configuration, /docs/steering; #4769). The app is
		// found by the kiro-cli program alone (apps): ~/.kiro is Kiro
		// Crew's and the Kiro IDE's too
		d := filepath.Join(h, ".kiro")
		t.Instructions = filepath.Join(d, "steering", "AGENTS.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "settings", "mcp.json"), Format: fmtKiro}
		t.Skills = filepath.Join(d, "skills")
	case "ante":
		// Ante reads the servers in mcp.json in its folder (a.Dir: ANTE_HOME,
		// else ~/.ante) under mcpServers, shared by every profile, and never
		// writes that file: ante mcp add writes settings.json, whose
		// mcp_servers and a project's .mcp.json replace a server of the same
		// name (docs.antigma.ai, extend/mcp). Its skills and AGENTS.md are
		// left alone: it loads ~/.claude/skills and ~/.agents/skills, and an
		// ~/.ante/AGENTS.md, even an empty one, would stop it falling back
		// to ~/.claude/CLAUDE.md
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtAnte}
	case "deeptutor":
		// Open DeepTutor reads the deployment's MCP servers from
		// data/user/settings/mcp.json in its runtime home (a.Dir), beside
		// the model catalog magpie wires, and gives every one to the
		// desktop's own account. It reads the file at the first turn after
		// it starts and again only when its own settings page saves it,
		// which writes the whole file through a temporary one renamed over
		// it and keeps no lock (DeepTutor v1.7.7 services/mcp/config.py
		// save_mcp_config, manager.py ensure_started): magpie writes
		// through a temporary file too, and an open DeepTutor picks the
		// servers up when it starts again. Its skills are left alone
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "data", "user", "settings", "mcp.json"), Format: fmtDeepTutor}
	case "juggler":
		// Juggler reads its MCP servers from mcp.json in its config folder
		// (agent.jugglerDir: JUGGLER_CONFIG_DIR, else ~/.juggler on macOS
		// and Windows, $XDG_CONFIG_HOME/juggler on Linux), again each time
		// its MCP manager lists, starts or calls one, and writes it back
		// keeping every key it doesn't know (cmd/juggler/mcp config.go,
		// manager.go reconcile, juggler-ai/juggler v0.8.5). Its skills are
		// the folders in skills there and in ~/.agents/skills, but its scan
		// keeps an entry only when os.ReadDir says it is a folder
		// (discoverSkills in cmd/juggler/core/skills.go), so a link to the
		// library's skill is skipped: it gets copies (takesCopies), and
		// isn't a reader of ~/.agents/skills here, where magpie's entries
		// are links
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtJuggler}
		t.Skills = filepath.Join(a.Dir, "skills")
		t.Copy = takesCopies(a.ID)
	case "trae-cn":
		// TRAE CN 2.3.105403 reads its skills from <home>/<dataFolderName>/
		// skills, ~/.trae-cn/skills (docs.trae.cn/ide_skills), and the
		// mcpServers of mcp.json in its userData's User folder, with a JSONC
		// parser and a watch on the file (apps). Its skills are found by a
		// loader in its Rust agent (libai_agent) that nothing shows
		// following a link, so it gets copies (takesCopies)
		t.MCP = &mcpFile{Path: a.Path, Format: fmtTrae}
		t.Skills = filepath.Join(h, ".trae-cn", "skills")
		t.Copy = takesCopies(a.ID)
	case "liveagent":
		// LiveAgent's engine, K-brain, keeps its MCP servers in
		// config.json.live-mcp.json beside its config.json, in the folder
		// LiveAgent hands it as $LIVEAGENT_HOME (agent.liveAgentDir), and
		// its own skills in skills there, as copies: it refuses a link in
		// a skill's path. A skill there is used once it is picked in
		// skills-settings.json (liveagent.go; K-brain 507f560 cmd/kn/
		// backend.go, internal/skills/managed.go; zero2sin on Discord)
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, liveAgentMCP), Format: fmtLiveAgent}
		t.Skills = filepath.Join(a.Dir, "skills")
		t.Copy = true
	case "claude-science":
		// Claude Science's daemon finds its skills in its org's folder
		// and runs the servers of local-mcp.json, both where its
		// config.toml puts them (science.go); it skips a skill that is a
		// link, so it gets copies, and a config it can't read is one
		// magpie writes nothing by
		scienceTarget(t, h, filepath.Join(h, ".claude-science"), nil)
	case "pi-desktop":
		// PI-Desktop's host reads its user-wide MCP servers, a file each,
		// from servers and its skills from skills in $PI_DESKTOP_AGENTS_DIR,
		// else ~/.agents, and puts ~/.pi/agent/AGENTS.md before a
		// project's instructions in every session, that file alone
		// (pidesktop.go). That is Pi's own file, shared with the pi target
		// (instrOwner writes it once); while it isn't there and Pi reads a
		// CLAUDE.md of the user's there, an AGENTS.md of magpie's would
		// take its place in Pi, so PI-Desktop gets none.
		if d, err := piDesktopAgentsDir(h); err == nil {
			t.MCP = &mcpFile{Path: filepath.Join(d, "servers"), Format: fmtPIDesktop}
			t.Skills = filepath.Join(d, "skills")
		}
		pd := filepath.Join(h, ".pi", "agent")
		if own := firstThere(pd, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD"); filepath.Base(own) == "AGENTS.md" || filepath.Clean(agent.PiDir(h)) != pd {
			t.Instructions = filepath.Join(pd, "AGENTS.md")
		}
	case "openclaw":
		// OpenClaw keeps its MCP servers under mcp.servers in the
		// openclaw.json magpie sets its model in (agent.openClawPaths),
		// and takes a change to mcp without a restart (OpenClaw
		// 2026.11.6 docs/cli/mcp.md, config-reload-plan "mcp" hot;
		// JeffreyCalm on X)
		t.MCP = &mcpFile{Path: a.Path, Format: fmtOpenClaw}
	case "openmausbot":
		// OpenMausBot offers every bot, whatever its engine, the skills
		// in its imported-skills store, a copy each with its entry in
		// the store's index; its own skill folders are read by its
		// Claude and Codex engines alone (server/imported-skills.ts
		// nativeSkillFolders, OpenMausBot 0.1.188; j8qrlPuu2Rd8myv on X)
		t.OMB = a.Dir
		t.Skills = filepath.Join(a.Dir, "imported-skills")
		t.Copy = true
	case "claude-desktop":
		// Claude Desktop reads only commands from its file: a remote server
		// is added in its own Connectors settings, or, on magpie's gateway,
		// goes into magpie's profile (desktop_managed.go). In its 3p mode
		// (magpie's gateway, or any other) it reads the file in Claude-3p
		// instead, so where that folder is the servers go into both: each
		// mode finds them, a switch between the two leaves nothing behind
		// in either
		t.MCP = &mcpFile{Path: filepath.Join(filepath.Dir(a.Path), "claude_desktop_config.json"), Format: fmtDesktop, Managed: agent.DesktopProfiles(h, false)}
		for _, p := range agent.DesktopConfigs3p(h) {
			if p != t.MCP.Path && isDir(filepath.Dir(p)) {
				t.MCP.Also = append(t.MCP.Also, p)
			}
		}
		// Cowork's skills, in every account's skills-plugin (#638)
		if t.Desktop = desktopSkillRoots(a.Dir); len(t.Desktop) > 0 {
			t.Skills = filepath.Join(t.Desktop[0], "skills")
		}
	case agent.DesktopTwinID:
		// Claude Magpie, the isolated Desktop: its servers in the one file
		// it reads, its Cowork skills in its own skills-plugin, neither
		// the user's own Desktop's (xMopf7RF on X)
		t.MCP = &mcpFile{Path: a.Path, Format: fmtDesktop, Managed: agent.DesktopProfiles(h, true)}
		if t.Desktop = desktopSkillRootsIn([]string{a.Dir}); len(t.Desktop) > 0 {
			t.Skills = filepath.Join(t.Desktop[0], "skills")
		}
	default:
		if a.Plugin != "" {
			return pluginTarget(a)
		}
		return nil
	}
	return t
}

// setMiniMaxTarget is a MiniMax Code's: the default one's, or a profile's
// (agent.miniMaxProfiles), whose data folder holds the same files.
func setMiniMaxTarget(t *Target, a *agent.Agent) {
	// MiniMax Code loads the skills in its data folder (a.Dir,
	// appdir.MiniMaxDirIn: $MINIMAX_DATA_DIR, the folder its desktop app
	// moved it to, else ~/.minimax)
	t.Skills = filepath.Join(a.Dir, "skills")
	// and the servers you define yourself from mcp.json there, the CLI
	// and the desktop app alike (@minimax-ai/code 0.8.8's chunks:
	// McpStore's filePath is <dataDir>/mcp.json). The desktop app
	// writes each under mcpServers as Claude Code's shape (type, url,
	// headers, command, args, env) plus enabled, configured and builtin,
	// which stay the user's; timeout is a tool call's, in ms. It
	// expands no ${NAME} anywhere in an entry (a command's env is its
	// own, filtered of keys and tokens, with the entry's on top)
	t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtClaude, Literal: true}
	// and AGENTS.md there before every conversation: global
	// instructions are <dataDir>/AGENTS.md (readGlobalInstructions,
	// @minimax-ai/code 0.7.6's chunks)
	t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
}

func setOmpTarget(t *Target, a *agent.Agent) {
	d := a.Dir
	t.Instructions = filepath.Join(d, "AGENTS.md")
	// omp reads mcpServers from its agent folder's mcp.json
	// (discovery/builtin.ts), type choosing the transport
	t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtOmp}
	t.Skills = filepath.Join(d, "skills")
	t.SharedToo = since(ompVersionFor(a), ompSharedSince)
}

// scienceTarget gives t Claude Science's skills and servers for the home
// folder h, as the daemon there finds them (sciencePlaces). While where
// they are can't be told, nothing is written and each sync says why, at
// the places it has with no config.toml, for the agent to be listed.
func scienceTarget(t *Target, h, dir string, linux func(string) string) {
	skills, mcp, err := sciencePlaces(h, dir, linux)
	if err != nil {
		t.Unreached = err
		skills, mcp = filepath.Join(dir, "skills"), filepath.Join(dir, "mcp", scienceMCP)
	}
	t.MCP = &mcpFile{Path: mcp, Format: fmtScience}
	t.Skills = skills
	t.Copy = true
}

// firstThere is the first of names in dir that is there, as an agent that
// reads only the first of them finds it; the first name when none is.
func firstThere(dir string, names ...string) string {
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			return filepath.Join(dir, n)
		}
	}
	return filepath.Join(dir, names[0])
}

// contextFile is the name of the file Qwen Code, or Qoder, reads its
// user-wide instructions from: the first of its settings' context.fileName,
// a name or a list of them, else def (Qwen's packages/cli/src/config/
// config.ts sets it with setMemoryFilename, which trims each name and skips
// an empty one).
func contextFile(settings, def string) string {
	raw, _ := os.ReadFile(settings)
	v := gjson.GetBytes(jsonc.ToJSON(raw), "context.fileName")
	names := []gjson.Result{v}
	if v.IsArray() {
		names = v.Array()
	}
	for _, n := range names {
		if name := strings.TrimSpace(n.String()); n.Type == gjson.String && name != "" {
			return name
		}
	}
	return def
}

// reasonixState is Reasonix's state folder: $REASONIX_STATE_HOME, else
// [storage] state in its config.toml, else its home (Roots.Dir in
// internal/contract/config/storage_roots.go, readStorageDirs in
// storage_config.go).
func reasonixState(a *agent.Agent) string {
	d := appdir.Getenv("REASONIX_STATE_HOME")
	if strings.TrimSpace(d) == "" {
		st, _ := edit.GetTOMLTable(a.Path, "storage")
		d = st["state"]
	}
	if d = strings.TrimSpace(os.ExpandEnv(d)); d == "" {
		return a.Dir
	}
	if d == "~" || strings.HasPrefix(d, "~/") || strings.HasPrefix(d, `~\`) {
		d = filepath.Join(home(), strings.TrimLeft(d[1:], `/\`))
	}
	if abs, err := filepath.Abs(d); err == nil {
		d = abs
	}
	return d
}

// pluginMCP is each MCP format an agent plugin may name
// (agentplug.MCPFormats), by name.
var pluginMCP = map[string]mcpFormat{
	"alma": fmtAlma, "antigravity": fmtAntigravity, "claude": fmtClaude,
	"cline": fmtCline, "codex": fmtCodex, "commandcode": fmtCommandCode,
	"copilot": fmtCopilot, "crush": fmtCrush, "cursor": fmtCursor,
	"devin": fmtDevin, "freehand": fmtFreehand, "gemini": fmtGemini,
	"goose": fmtGoose, "grok": fmtGrok,
	"hermes": fmtHermes, "kimi": fmtKimi, "omp": fmtOmp, "opencode": fmtOpenCode,
	"zed": fmtZed,
}

// pluginTarget is where an agent a plugin adds reads the Library's three,
// as its agent.library says; nil when it names none. A path that isn't
// absolute once ~ and $VAR are expanded is left out: relative to what, no
// one knows.
func pluginTarget(a *agent.Agent) *Target {
	list, _ := agentplug.List()
	var l agentplug.Places
	for _, p := range list {
		if p.Spec == a.Plugin {
			l = p.Desc.Library
		}
	}
	at := func(p string) string {
		if p == "" {
			return ""
		}
		if p = agent.PluginPath(p); !filepath.IsAbs(p) {
			return ""
		}
		return p
	}
	t := &Target{Agent: a, Instructions: at(l.Instructions), Skills: at(l.Skills)}
	if f, ok := pluginMCP[l.MCPFormat]; ok && at(l.MCP) != "" {
		t.MCP = &mcpFile{Path: at(l.MCP), Format: f}
	}
	if t.Instructions == "" && t.MCP == nil && t.Skills == "" {
		return nil
	}
	return t
}

// wslTargetOf is where an agent in a WSL distro keeps them: its files at
// their defaults under the distro's $HOME (the distro's variables that
// move them aren't read), opened through \\wsl.localhost; nil while the
// distro is stopped, which opening them would start (asked again here: the
// agent may have been made before the user stopped it). What is written is
// the same as for this machine's agent: nothing in it names a place on
// Windows, and each skill is a link the distro makes to magpie's one copy
// of it there (wsl_skills.go).
func wslTargetOf(a *agent.Agent) *Target {
	h := a.Home
	if h == "" || !agent.WSLRunning(a.WSL) {
		return nil
	}
	t := &Target{Agent: a}
	// a folder there that is a link is opened where it leads (#4502)
	j := func(elem ...string) string { return wslOpen(t, filepath.Join(elem...)) }
	id, _, _ := strings.Cut(a.ID, "@")
	switch id {
	case "claude":
		d := j(h, ".claude")
		t.Instructions = filepath.Join(d, "CLAUDE.md")
		t.MCP = &mcpFile{Path: j(h, ".claude.json"), Format: fmtClaude}
		t.Skills = filepath.Join(d, "skills")
		t.Settings = filepath.Join(d, "settings.json")
	case "codex":
		d := j(h, ".codex")
		t.Instructions = filepath.Join(d, "AGENTS.md")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "config.toml"), Format: fmtCodex}
		t.Skills = filepath.Join(d, "skills")
	case "pi":
		// its MCP servers go where the Pi installed there reads them, as on
		// this machine (piMCP): its version is what the distro's pi said
		// at the probe, and its extensions are those its settings.json and
		// the distro's npm folders have (leokon on Discord: only the
		// Windows Pi was offered MCP servers)
		d := j(h, ".pi", "agent")
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP, t.MCPVia = piMCP(h, d, piVersion(a), wslPiRoots(h))
		t.Skills = filepath.Join(d, "skills")
	case "omo":
		d := j(h, ".omo", "agent")
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtPiNative, Call: &omoCallKey}
		t.Skills = filepath.Join(d, "skills")
	case "mu":
		d := j(h, ".mu", "agent")
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtPiNative}
		t.Skills = filepath.Join(d, "skills")
	case "feynman":
		d := j(h, ".feynman", "agent")
		t.Instructions = firstThere(d, "AGENTS.md", "AGENTS.MD", "CLAUDE.md", "CLAUDE.MD")
		t.Override = filepath.Join(d, "AGENTS.override.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtPiNative}
		t.Skills = filepath.Join(d, "skills")
	case "gemini":
		// as targetOf's, under the distro's home
		d := j(h, ".gemini")
		t.Instructions = filepath.Join(d, "GEMINI.md")
		t.MCP = &mcpFile{Path: filepath.Join(d, "settings.json"), Format: fmtGemini}
		t.Skills = filepath.Join(d, "skills")
	case "agy":
		// as targetOf's, under the distro's home
		d := j(h, ".gemini", "config")
		t.Instructions = j(h, ".gemini", "GEMINI.md")
		t.Former = []string{filepath.Join(d, "GEMINI.md")}
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp_config.json"), Format: fmtAntigravity}
		t.Skills = filepath.Join(d, "skills")
		// copies, not links to magpie's copy in the distro (linkBlind)
		t.Copy = slices.Contains(linkBlind, "agy")
	case "alma":
		// as targetOf's, under the distro's home: an Alma there (its
		// desktop app or alma-server, whichever folder keeps its data)
		// reads ~/.config/alma's skills, mcp.json and USER.md, and the
		// skills of the distro's Claude Code and Codex besides
		d := j(h, ".config", "alma")
		t.Instructions = filepath.Join(d, "USER.md")
		t.Profile = true
		t.Skills = filepath.Join(d, "skills")
		t.MCP = &mcpFile{Path: filepath.Join(d, "mcp.json"), Format: fmtAlma}
		at := strings.SplitN(a.ID, "@", 2)[1]
		t.SkillsAlso = []string{"claude@" + at, "codex@" + at}
	case "crush":
		// its crush.json is the distro's ~/.config/crush's (agent.crushIn),
		// CRUSH.md and skills beside it
		d := filepath.Dir(a.Path)
		t.Instructions = filepath.Join(d, "CRUSH.md")
		t.MCP = &mcpFile{Path: a.Path, Format: fmtCrush}
		t.Skills = filepath.Join(d, "skills")
		t.SkillsAlso = []string{"claude@" + strings.SplitN(a.ID, "@", 2)[1]}
	case "cline":
		// beside its providers.json; the distro's CLINE_MCP_SETTINGS_PATH
		// isn't read
		t.MCP = &mcpFile{Path: filepath.Join(filepath.Dir(a.Path), "cline_mcp_settings.json"), Format: fmtCline}
		t.Skills = filepath.Join(a.Dir, "skills")
	case "codebuddy":
		t.MCP = &mcpFile{Path: codebuddyMCPIn(a.Dir, h), Format: fmtClaude, NoCallKey: true}
		t.Skills = filepath.Join(a.Dir, "skills")
		t.Instructions = firstThere(a.Dir, "CODEBUDDY.md", "CODEBUDDY.mdc")
	case "kimi":
		// its folder is the distro's (agent.kimiDir); the new Kimi Code's
		// AGENTS.md is in it. The skills it shares with other agents (the
		// distro's ~/.agents/skills) aren't given here
		t.MCP = &mcpFile{Path: filepath.Join(a.Dir, "mcp.json"), Format: fmtKimi}
		if filepath.Base(a.Dir) == ".kimi-code" {
			t.Instructions = filepath.Join(a.Dir, "AGENTS.md")
		}
	case "claude-science":
		// its folder is the distro's ~/.claude-science (agent.scienceInWSL);
		// a path its config.toml names is the distro's
		scienceTarget(t, h, j(h, ".claude-science"), func(p string) string {
			o, err := agent.WSLLocal(a, p)
			if err != nil && t.Unreached == nil {
				t.Unreached = err
			}
			return o
		})
	case "goose":
		// its config.yaml is the distro's ~/.config/goose's; the skills it
		// reads first are the distro's ~/.agents/skills, which aren't
		// given here
		t.Instructions = filepath.Join(filepath.Dir(a.Path), ".goosehints")
		t.MCP = &mcpFile{Path: a.Path, Format: fmtGoose}
	default:
		return wslOwnFolder(a)
	}
	wslOpened(t)
	wslStored(t, h)
	if t.MCP != nil {
		// a Windows program isn't given to it (mcpFile.side)
		t.MCP.WSL, t.MCP.Distro, t.MCP.Home = true, a.WSL, linuxHome(h)
	}
	return t
}

// wslOpen is path, one of t's in a WSL distro, where magpie can open it
// (agent.WSLOpen): below a link the distro has, where the link leads,
// since nothing below one can be opened through \\wsl.localhost. A link
// that couldn't be resolved leaves path as it is and t unreached.
func wslOpen(t *Target, path string) string {
	if path == "" {
		return ""
	}
	if err := t.Agent.Unreached(); err != nil && t.Unreached == nil {
		t.Unreached = err
	}
	o, err := agent.WSLOpen(t.Agent, path)
	if err != nil {
		if t.Unreached == nil {
			t.Unreached = err
		}
		return path
	}
	return o
}

// wslOpened opens each of t's paths where magpie can (wslOpen): a link
// below the agent's folder, its skills folder one, as well as the folder.
func wslOpened(t *Target) {
	for _, p := range []*string{&t.Instructions, &t.Override, &t.Skills, &t.Settings} {
		*p = wslOpen(t, *p)
	}
	if t.MCP != nil {
		t.MCP.Path = wslOpen(t, t.MCP.Path)
		for _, ps := range [][]string{t.MCP.Also, t.MCP.Extra} {
			for i := range ps {
				ps[i] = wslOpen(t, ps[i])
			}
		}
	}
}

// ownFolder are the agents that keep all the library gives them in their
// own folder (a.Dir, or beside a.Path), read from no variable of this
// machine's and from nothing under its home: one magpie found in a distro
// has that folder at the distro's home already, so its target there is
// the one targetOf makes on this machine, given copies (#1323).
var ownFolder = map[string]bool{
	"hermes": true, "omp": true, "opencode": true, "mimocode": true, "droid": true,
	"grok": true, "kigi": true, "commandcode": true, "atomcode": true, "qoder": true, "qoder-cn": true,
	"minimax-code": true, "fx": true, "dsh": true, "qwen": true, "openclaw": true,
	"ante": true,
}

// wslOwnFolder is the target of a, an agent in a running WSL distro that
// keeps everything in its own folder; nil for any other.
func wslOwnFolder(a *agent.Agent) *Target {
	id, at, _ := strings.Cut(a.ID, "@")
	base, _, _ := strings.Cut(id, "#")
	if !ownFolder[base] {
		return nil
	}
	local := *a
	local.ID, local.WSL = id, ""
	var t *Target
	if strings.HasPrefix(id, "omp#") {
		// The profile's version is the distro's probed omp, not this
		// computer's PATH. Keep the WSL agent while making its own-folder
		// target so ompVersionFor reads that version.
		t = &Target{Agent: a}
		setOmpTarget(t, a)
	} else {
		t = targetOf(&local)
	}
	if t == nil {
		return nil
	}
	t.Agent, t.Copy = a, false
	wslOpened(t)
	wslStored(t, a.Home)
	if t.MCP != nil {
		t.MCP.WSL, t.MCP.Distro, t.MCP.Home = true, a.WSL, linuxHome(a.Home)
	}
	// the skills it reads besides its own are those agents' in the same
	// distro, not this machine's
	for i, o := range t.SkillsAlso {
		t.SkillsAlso[i] = o + "@" + at
	}
	return t
}

// apps are what the library can give MCP servers to that aren't agents
// magpie sets up: known by the folder they keep their settings in
// (Claude Desktop; on Windows by its program, agent.DesktopApp), or by
// their program alone (Kiro CLI), or a bot made in one (Orca).
func apps() []*agent.Agent {
	// Desktop's own folder (%APPDATA%\Claude on Windows, the MSIX
	// package's for a packaged Desktop, which doesn't see a file written
	// into %APPDATA%). Desktop only ever run in its 3p mode has no Claude
	// folder, only Claude-3p: its file is the one there
	d := desktopdir.Here()
	home, _ := os.UserHomeDir()
	dir := d.Data
	if !isDir(dir) && isDir(d.ThreeP) {
		dir = d.ThreeP
	}
	out := []*agent.Agent{
		agent.DesktopApp(home, dir, filepath.Join(dir, "claude_desktop_config.json")),
	}
	// Claude Magpie, the isolated Desktop, an app of its own (xMopf7RF on X)
	if tw := agent.DesktopTwinApp(home); tw != nil {
		out = append(out, tw)
	}
	// Kiro CLI (#4769) is no agent magpie wires a model into, but the
	// library can give it skills, MCP servers and instructions. It is
	// found by the kiro-cli program alone — PATH, ~/.local/bin, Kiro
	// CLI.app, where provider.KiroExecutable looks — never by ~/.kiro,
	// which Kiro Crew and the Kiro IDE keep too. Bin is the path itself,
	// so a copy the installer put where magpie's PATH doesn't reach is
	// found as it was (Detected looks a Bin up by PATH alone). It is
	// listed when kiro-cli isn't found too, and then not Detected, so not
	// a target: held still lists one uninstalled with what magpie gave it,
	// for that to be unticked and taken out of ~/.kiro
	bin := provider.KiroExecutable()
	if bin == "" {
		bin = "kiro-cli"
	}
	out = append(out, &agent.Agent{ID: "kiro-cli", Name: "Kiro CLI", Icon: "kiro-color", Bin: bin})
	// TRAE CN (#5889), ByteDance's VS Code fork, is no agent magpie wires
	// a model into either. It is found by its Electron userData, named for
	// its product.json nameShort "Trae CN" (~/Library/Application
	// Support/Trae CN, %APPDATA%\Trae CN, ~/.config/Trae CN), which holds
	// the user-wide mcp.json it reads (TRAE CN 2.3.105403's workbench:
	// joinPath(userSettingsResource, "..", "mcp.json")). Its skills are
	// in ~/.trae-cn, a folder named for its dataFolderName that the
	// international Trae's ~/.trae is not
	if d, err := os.UserConfigDir(); err == nil {
		dir := filepath.Join(d, "Trae CN")
		out = append(out, &agent.Agent{ID: "trae-cn", Name: "TRAE CN", Icon: "trae", Dir: dir, Path: filepath.Join(dir, "User", "mcp.json")})
	}
	// the bots made in Orca, each with skills of its own (#11377)
	return append(out, agent.OrcaBots(home)...)
}

// pickOnly is whether the agent is given only what the user picks it for:
// a new skill or plugin, which starts on every agent here, leaves it out.
// An Orca bot has a job of its own, and there may be a dozen, so none is
// handed a skill it wasn't given by name (#11377). Its own skills are left
// where they are: not listed to bring in, and one by the name of a skill
// picked for it stays until the user settles it (syncSkills).
func pickOnly(id string) bool { return strings.HasPrefix(id, "orca#") }

// Targets are the agents on this machine that magpie can give any of the
// three to, in the order the rest of magpie lists them.
func Targets() []*Target { return targets(false) }

// everyTarget is Targets with the agents gone for their CLI too: a folder
// an uninstall left behind is still that agent's own, which a project or
// an instruction set is never kept in.
func everyTarget() []*Target { return targets(true) }

func targets(gone bool) []*Target {
	out, _ := targetsAsleep(gone)
	return out
}

// detectAgents is agent.All, which finds each agent on PATH and in its
// folders: seconds on Windows, so a change finds them once, not once for
// each skill it settles (zysicyj on X). A test counts the finds.
var detectAgents = agent.All

// targetsAsleep is targets, and the agents in WSL distros that aren't
// running now: none is a target, as its files can't be opened without
// starting the distro, but the page lists them (asleepView). Each running
// one's places are kept for when it is stopped (keepShape). Each agent's
// command is looked for under one stamp of the PATH folders (proc.Steady).
func targetsAsleep(gone bool) (out []*Target, asleep []*agent.Agent) {
	proc.Steady(func() { out, asleep = targetsAsleepNow(gone) })
	return out, asleep
}

func targetsAsleepNow(gone bool) ([]*Target, []*agent.Agent) {
	out, asleep, _ := targetsLooked(gone)
	return out, asleep
}

// knownTargets is Targets, and the names of the agents left out of it only
// because a look at whether they are here hasn't answered (agent's
// detectWait): such an agent may be here, with a config nothing read.
func knownTargets() (out []*Target, unknown []string) {
	proc.Steady(func() { out, _, unknown = targetsLooked(false) })
	return out, unknown
}

// here is whether a is here or its shared folder is (Detected or
// SharedHere), and whether that is known: a "no" is known only when
// both looks answered.
func here(a *agent.Agent) (ok, known bool) {
	d, dk := a.DetectedAnswer()
	if d {
		return true, true
	}
	sh, sk := a.SharedHereAnswer()
	if sh {
		return true, true
	}
	return false, dk && sk
}

func targetsLooked(gone bool) ([]*Target, []*agent.Agent, []string) {
	var out []*Target
	var asleep []*agent.Agent
	var unknown []string
	own := map[string]bool{}
	for _, a := range apps() {
		own[a.ID] = true
	}
	detected := map[string]bool{}
	cliMissing := map[string]bool{}
	for _, a := range detectAgents() {
		// the agents here, and a folder an agent shares with its vendor's
		// other app when only that app is here: the Cursor editor reads
		// ~/.cursor's mcp.json and skills with no cursor-agent installed
		d, dk := a.DetectedAnswer()
		if d {
			detected[a.ID] = true
		} else if sh, sk := a.SharedHereAnswer(); !sh {
			if !dk || !sk {
				unknown = append(unknown, a.Name)
			}
			continue
		}
		// an app magpie also sets up as an agent (Claude Desktop) keeps its
		// MCP servers where apps says, once
		if own[a.ID] {
			continue
		}
		// an uninstall that left the folder behind (#2177, #2173): the
		// Agents page calls the agent gone and offers none of its settings,
		// since nothing reads them; the library gives nothing to it either,
		// unless an app of its vendor's reads the folder too: VS Code's
		// Copilot reads ~/.copilot's copilot-instructions.md with no
		// Copilot CLI here
		if !gone && a.CLIMissing() {
			cliMissing[a.ID] = true
			if read, known := a.SharedReadAnswer(); !read {
				if !known {
					unknown = append(unknown, a.Name)
				}
				continue
			}
		}
		if isAsleep(a) {
			asleep = append(asleep, a)
			noteUp(a.WSL, false)
			continue
		}
		if t := targetOf(a); t != nil && t.open() {
			out = append(out, t)
		}
	}
	for _, a := range apps() {
		if ok, known := here(a); !ok {
			if !known {
				unknown = append(unknown, a.Name)
			}
			continue
		}
		if t := targetOf(a); t != nil && t.open() {
			out = append(out, t)
		}
	}
	for _, t := range out {
		if detected[t.Agent.ID] && !cliMissing[t.Agent.ID] {
			continue
		}
		for _, id := range t.Agent.SharedApps() {
			if detected[id] {
				t.SharedBy = append(t.SharedBy, id)
			}
		}
	}
	out = oneClient(out)
	agySharedBoth(out)
	readsWith(out)
	sameWith(out)
	for _, t := range out {
		if t.Agent.WSL != "" {
			keepShape(t)
		}
	}
	return out, asleep, unknown
}

// hiddenTarget reports whether t is hidden by settings' AgentsHidden:
// its own id, a plugin agent it covers (one_client.go), or — when it is
// here only for its vendor's other apps (SharedBy, #10798) — every one
// of those apps.
func hiddenTarget(t *Target, hidden []string) bool {
	return hiddenAs(t.Agent.ID, t.Covers, t.SharedBy, hidden)
}

// HiddenIn is hiddenTarget for an agent of the Library's view: what
// `magpie library plugin install` leaves out, as the page does
func (a AgentView) HiddenIn(hidden []string) bool {
	return hiddenAs(a.ID, a.Covers, a.SharedBy, hidden)
}

func hiddenAs(id string, covers, sharedBy, hidden []string) bool {
	if slices.Contains(hidden, id) {
		return true
	}
	for _, id := range covers {
		if slices.Contains(hidden, id) {
			return true
		}
	}
	if len(sharedBy) > 0 {
		for _, id := range sharedBy {
			if !slices.Contains(hidden, id) {
				return false
			}
		}
		return true
	}
	return false
}

// held are the agents not among have (Targets) — uninstalled, or gone for
// their CLI — that the library still gives something, or that hold a skill,
// server or hook magpie put there: each is listed on the rows of what it
// has, for that to be unticked and taken out of it, and on no other row
// (@jiahao_jayden on X: an agent that isn't installed was on every row). A
// sync gives them nothing new (Gone).
func (l *Library) held(have []*Target) []*Target {
	in := map[string]bool{}
	for _, t := range have {
		in[t.Agent.ID] = true
		// a plugin's agent another covers is no agent gone: what was
		// given to it is the other's (one_client.go)
		for _, id := range t.Covers {
			in[id] = true
		}
	}
	// what magpie wrote here, not a tick: one a synced library brought from
	// another computer for an agent this one never had is nothing to take
	// out of it, and listed on every row of the servers and skills ticked
	// for it (izhidigua on X: MCP listed the Claude family and Pi, which
	// aren't installed, and Skills didn't)
	has := func(id string) bool {
		a := l.Applied[id]
		return a != nil && (len(a.Skills) > 0 || len(a.MCP) > 0 || len(a.Hooks) > 0 || len(a.Env) > 0 || a.Router || len(a.RouterRules) > 0)
	}
	var out []*Target
	for _, a := range append(apps(), agent.All()...) {
		if in[a.ID] || a.WSL != "" || !has(a.ID) {
			continue
		}
		in[a.ID] = true
		if t := targetOf(a); t != nil && t.open() {
			// what it was given is still where magpie put it: an
			// uninstall that took the agent's folders with it took
			// magpie's things too, and the agent holds nothing (windy on
			// Discord: uninstalled agents with their folders deleted
			// stayed on every skill's row)
			t.left = goneLeft(t, l.Applied[a.ID])
			if !t.left.any() {
				continue
			}
			t.Gone = true
			out = append(out, t)
		}
	}
	return out
}

// goneKinds are the kinds of what magpie gave an agent no longer
// installed here that it still holds.
type goneKinds struct{ skills, mcp, hooks, env bool }

func (k goneKinds) any() bool { return k.skills || k.mcp || k.hooks || k.env }

// names are k's kinds as AgentView.Holds says them.
func (k goneKinds) names() []string {
	var out []string
	for _, n := range []struct {
		on   bool
		name string
	}{{k.skills, "skills"}, {k.mcp, "mcp"}, {k.hooks, "hooks"}, {k.env, "env"}} {
		if n.on {
			out = append(out, n.name)
		}
	}
	return out
}

// goneLeft is which of what a records as given to t (an agent not
// installed here) are still on disk: its skills folder (or Claude
// Desktop's skills plugins, OpenMausBot's store, and the settings.json
// holding the skill router's rules), its MCP file, the
// file its hooks are in and the one its variables are in. Only a place
// known to be gone holds nothing: a look that fails for another reason
// is unknown, and the agent is listed for it still (leftAt).
func goneLeft(t *Target, a *Applied) goneKinds {
	var k goneKinds
	if a == nil {
		return k
	}
	if len(a.Skills) > 0 || a.Router {
		k.skills = leftAt(t.Skills) || leftAt(t.OMB) || slices.ContainsFunc(t.Desktop, leftAt)
	}
	// the router's rules in Claude Code's settings.json go with its skills
	if len(a.RouterRules) > 0 && leftAt(t.Settings) {
		k.skills = true
	}
	if len(a.MCP) > 0 {
		k.mcp = t.MCP != nil && leftAt(t.MCP.Path)
	}
	if len(a.Hooks) > 0 {
		sp, _ := hookSpecOf(t)
		k.hooks = sp == nil || leftAt(sp.path)
	}
	if len(a.Env) > 0 {
		p, _ := envFile(t)
		k.env = p == "" || leftAt(p)
	}
	return k
}

// leftAt is whether p is on disk, or may be: only a look that says it
// isn't there (not exist) is an answer of "gone".
func leftAt(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Lstat(p)
	return !errors.Is(err, fs.ErrNotExist)
}

// junctionBlind are the agents that, on Windows, skip a junction in a
// skills folder while they take a folder or a symlink there: Go programs
// whose walk keeps an entry only when it IsDir or is a ModeSymlink, and Go
// from 1.23 lists a junction as neither but ModeIrregular. Antigravity,
// the app and agy alike (customizations' discoverInSubDirsFiltered, #5107,
// #6610), and Crush (internal/skills on fastwalk with Follow, which follows
// only a ModeSymlink). magpie's link on Windows is a junction when the
// user may not make a symlink (dirLink, #973), so these get copies there:
// GetAllSkills of Antigravity 2.30's language server and Crush 0.101's
// prompt list a skill in a folder or behind a symlink, and not one behind
// a junction.
var junctionBlind = []string{"agy", "antigravity", "crush"}

// linkOS is the system magpie's links are made on, runtime.GOOS but in a
// test.
var linkOS = runtime.GOOS

// skipsJunctions is whether the agent skips magpie's links in its skills
// folders on this system (junctionBlind).
func skipsJunctions(id string) bool {
	return linkOS == "windows" && slices.Contains(junctionBlind, id)
}

// linkBlind are the agents that can't use a skill magpie gives them
// through a link, on every system, and use a real folder in its place.
// agy 1.5.14 on macOS lists a copied <project>/.agents/skills/<skill> and
// not the symlink to the library's (#7506, jinpwng on X; agy --print
// /skills, with a control repository listing none). agy 1.5.29 and 1.5.30
// on macOS list a skill behind a symlink in ~/.gemini/config/skills, but
// refuse a read_file of its SKILL.md through that link ("Matches hardcoded
// system protection boundary rule", no prompt, no rule over it), the
// router's and a skill's alike, wherever the link leads: ~/Documents too.
// The same file asked for at its real path is read, and so is a real file
// in ~/.gemini/config (#9867, kanshenmekanbiu on X; Linon419's table on
// magpie 0.1.6343). The app reads skills through the same customizations
// walk as agy, from the same folder (junctionBlind), so it is taken
// alike.
var linkBlind = []string{"agy", "antigravity"}

// skipsLinks is whether the agent is given copies of its skills rather
// than magpie's links, in its own folder and a project's, on this system:
// one that can't use a link (linkBlind) or, on Windows, skips a junction
// (skipsJunctions).
func skipsLinks(id string) bool {
	return skipsJunctions(id) || slices.Contains(linkBlind, id)
}

// projectCopies is whether the agent is given a copy in a project's
// skills folder rather than magpie's link.
func projectCopies(id string) bool {
	return skipsLinks(id) || takesCopies(id)
}

// sharedCopies is whether magpie's entries in ~/.agents/skills are copies
// rather than links: an agent that reads that folder (from agy 1.5.16 and
// the app 2.36.0, agySharedSince) can't use a link there (linkBlind).
// Every other reader of the folder takes a real folder as well, and the
// agy that reads it is given no entry of its own beside it, which it
// would list as a second skill by the name (#8390).
func sharedCopies(all []*Target) bool {
	return slices.ContainsFunc(all, func(t *Target) bool {
		return !t.Gone && t.Agent.WSL == "" && t.readsSharedDir() && slices.Contains(linkBlind, baseID(t))
	})
}

// takesCopies is whether the agent is given copies of its skills, in its
// own folder and a project's, on every system: TRAE CN's skills are read
// by its Rust agent (modules/ai-agent, 2.3.105403), which can't be seen
// to follow a link, so it gets real folders rather than links it may
// skip. Juggler skips one (targetOf's juggler).
func takesCopies(id string) bool { return id == "trae-cn" || id == "juggler" }

// readsShared are the agents that read ~/.agents/skills as well as their
// own folder (each one's docs or source): Kimi Code's own is
// ~/.kimi-code/skills besides it (#4379). OmO's engine, senpi, a fork of
// Pi from after Pi 0.54 (its oldest on npm is 0.74.0), reads it as Pi
// does (core/package-manager.js, userAgentsSkillsDir, @code-yeongyu/senpi
// 2026.5.13). ZCode reads it beside ~/.zcode/skills (#4987). mu is Pi
// 1.4.0 (core/package-manager.ts, qybaihe/mu b71cd18), Feynman's bundled
// Pi 1.7.0 too (core/package-manager.js). oi reads it
// before its own folder, a skill there by a name in both giving way
// (src/skills.zig, egoist/oi 83bb6e91). Prime Agent, StepCode and Paimon
// read it beside their own (see targetOf).
var readsShared = []string{"codex", "gemini", "opencode", "deveco", "crush", "dsh", "dsh-desktop", "ds-bot", "commandcode", "devin", "droid", "cline", "grok", "kigi", "grok-app", "fx", "alma", "kimi", "omo", "zcode", "mu", "feynman", "oi", "prime-agent", "stepcode", "paimon"}

// ownFolderToo are the readers of ~/.agents/skills that are read by
// something else too that reads their own folder alone, so each library
// skill they have through the shared folder is linked in their own as
// well. Codex: the ChatGPT app (26.1117.41037) registers only
// $CODEX_HOME/skills and its plugins' folders as the skill roots of its
// local Work executor (readCapabilityRoots, "codex-home-skills", in its
// app.asar), so a ChatGPT chat in Work finds no skill kept only in
// ~/.agents/skills (Young on Discord). Codex's own sessions (codex
// 0.171.0-alpha.13 in that app, 0.172.0) read both and list a skill
// reached by both once, by its real path.
func ownFolderToo(id string) bool { return id == "codex" }

// Pi reads ~/.agents/skills from 0.54.0 (2026-02-19, its CHANGELOG: "Added
// default skill auto-discovery for .agents/skills locations … global
// skills from ~/.agents/skills"; userAgentsSkillsDir in
// dist/core/package-manager.js, @earendil-works/pi-coding-agent 1.5.0),
// and omp from 11.0.0 (src/discovery/agents.ts, "Load skills from
// ~/.agents/skills"; 10.6.2 has no such provider). A Pi or omp whose
// version isn't known is taken for one before, as magpie took every Pi:
// it is given its own link, which a Pi from 0.68 reads once with the
// shared folder's (it dedupes skills by their real path).
const (
	piSharedSince  = "0.54.0"
	ompSharedSince = "11.0.0"
)

// agy reads ~/.agents/skills from 1.5.16 (its bundled CHANGELOG: "Added
// discovery of user-global skills in ~/.agents/skills", a skill by the
// same name in ~/.gemini taking precedence). The Antigravity app reads it
// through the same customizations code; 2.36.0 is the first it was seen
// in (#8390, with agy 1.5.20), and an app or agy whose version isn't
// known is taken for one before, given its own link as until now.
var agySharedSince = map[string]string{"agy": "1.5.16", "antigravity": "2.36.0"}

// agyVersion is agy's version, or the Antigravity app's; "" when not
// known.
var agyVersion = func(a *agent.Agent) string {
	if a.ID == "antigravity" {
		return a.AppVersion()
	}
	return a.InstalledVersion()
}

// ompVersion is the version of the omp in use, "" when not known.
var ompVersion = func(a *agent.Agent) string { return a.InstalledVersion() }

func ompVersionFor(a *agent.Agent) string {
	if a.WSL == "" && a.Bin == "" && strings.HasPrefix(a.ID, "omp#") {
		base := *a
		base.ID, base.Bin = "omp", "omp"
		return ompVersion(&base)
	}
	return ompVersion(a)
}

// since is whether version v, when known, is at or after first.
func since(v, first string) bool { return v != "" && !agent.Newer(first, v) }

// readsSharedDir is whether the agent reads ~/.agents/skills besides its
// own folder, so a skill kept there reaches it whatever is ticked.
// indexed is an agent whose skills are listed in a file of its own
// besides their folders (Claude Desktop's manifest, OpenMausBot's index):
// each is given a copy by a sync of its own, and its folder's skills
// that magpie didn't put there are its own, kept there.
func (t *Target) indexed() bool { return t.Desktop != nil || t.OMB != "" }

func (t *Target) readsSharedDir() bool {
	return t.SharedToo || slices.Contains(readsShared, t.Agent.ID)
}

// agySharedBoth keeps agy's and the Antigravity app's own links while
// either one reads no ~/.agents/skills: the two read the one
// ~/.gemini/config/skills, so a link left out for the app would be gone
// for an older agy too.
func agySharedBoth(ts []*Target) {
	var pair []*Target
	for _, t := range ts {
		if t.Agent.ID == "agy" || t.Agent.ID == "antigravity" {
			pair = append(pair, t)
		}
	}
	if len(pair) == 2 && pair[0].SharedToo != pair[1].SharedToo {
		pair[0].SharedToo, pair[1].SharedToo = false, false
	}
}

// readsWith adds to each agent's SkillsAlso the agents whose folder it
// reads skills from too: one that is the very same folder (Kimi Code's,
// Goose's and Cindy's, all ~/.agents/skills), or ~/.agents/skills for one
// that reads it besides its own — a skill magpie gives there once, for
// any of them, every one of them has.
func readsWith(ts []*Target) {
	real := make([]string, len(ts))
	for i, t := range ts {
		if t.Skills != "" {
			real[i] = realDir(t.Skills)
		}
	}
	shared := realDir(sharedSkillsDir())
	for i, t := range ts {
		for j, o := range ts {
			if i == j || real[i] == "" || real[j] == "" || slices.Contains(t.SkillsAlso, o.Agent.ID) {
				continue
			}
			if real[j] == real[i] || real[j] == shared && t.readsSharedDir() {
				t.SkillsAlso = append(t.SkillsAlso, o.Agent.ID)
			}
		}
	}
}

// open leaves out of the target each place a file stands where a folder
// of it would be — another tool's ~/.dsh or ~/.gemini: nothing can be
// written there, and the agent isn't reading anything from it — and says
// whether any place is left.
func (t *Target) open() bool {
	if t.Instructions != "" && agent.Taken(filepath.Dir(t.Instructions)) {
		t.Instructions, t.Override, t.Note, t.Front, t.Profile, t.Identity = "", "", "", "", false, false
	}
	if t.MCP != nil && slices.ContainsFunc(t.MCP.files(), func(p string) bool { return agent.Taken(filepath.Dir(p)) }) {
		t.MCP, t.MCPVia = nil, ""
	}
	if t.Skills != "" && agent.Taken(t.Skills) {
		t.Skills, t.SkillsAlso = "", nil
	}
	return t.Instructions != "" || t.MCP != nil || t.Skills != ""
}

func targetByID(id string) *Target {
	for _, t := range Targets() {
		if t.Agent.ID == id {
			return t
		}
	}
	return nil
}

// Takes is the id of the agent q names (its id, an alias, its name) when
// the library can give it kind — "instructions", "mcp" or "skills" — or
// why not: an agent it has no place for isn't recorded as getting it and
// then given nothing.
func Takes(q, kind string) (string, error) {
	var a *agent.Agent
	for _, x := range apps() {
		if strings.EqualFold(x.ID, q) || strings.EqualFold(x.Name, q) {
			a = x
		}
	}
	app := a != nil
	if a == nil {
		var err error
		if a, err = agent.Find(q); err != nil {
			return "", err
		}
	}
	// a plugin's agent that is a client magpie knows itself is given it
	// as that client (one_client.go): TRAE CN for trae-local
	if a.Plugin != "" && a.WSL == "" {
		if by := coveredBy(a.ID); by != nil {
			return Takes(by.Agent.ID, kind)
		}
	}
	what := map[string]string{"instructions": "instructions", "mcp": "MCP servers", "skills": "skills"}[kind]
	// one on another computer using the router (remote_agents.go) takes
	// its servers there, while it isn't on this one: an app found by its
	// program alone (Kiro CLI) too
	if kind == "mcp" && a.WSL == "" && isRemote(a.ID) && targetByID(a.ID) == nil {
		return a.ID, nil
	}
	// one on another computer syncing this library (elsewhere.go) is
	// given it there, when that computer told of a place for it
	if a.WSL == "" && elsewhereTakes(a.ID, kind) && targetByID(a.ID) == nil {
		return a.ID, nil
	}
	// an app found by its program alone (Kiro CLI), or by its own folder
	// (TRAE CN), that isn't here: told so, not recorded and then given
	// nothing, as Targets leaves it out
	if app && (a.Bin != "" || a.ID == "trae-cn") && !a.Detected() {
		return "", fmt.Errorf("%s isn't installed here; nothing reads its %s until it is", a.Name, what)
	}
	// gone for its CLI, as Targets leaves it out (#2254): told so, not
	// recorded and then given nothing ("every agent already has it")
	if a.CLIMissing() {
		return "", fmt.Errorf("%s's CLI isn't installed here; nothing reads its %s until it is installed again%s", a.Name, what, takenBy(kind, what))
	}
	// Selecting a WSL target is a user action: wait for wsl.exe's complete
	// running list so a busy Windows host does not call a live distro stopped
	// after the page's short probe timed out. A stopped distro still follows
	// the queued asleep path below.
	if a.WSL != "" {
		agent.WSLRunsAsked(a.WSL)
	}
	t := targetOf(a)
	// one covering a plugin's agent has that agent's place for a kind it
	// has none of its own for (one_client.go)
	if a.WSL == "" {
		if x := targetByID(a.ID); x != nil && len(x.Covers) > 0 {
			t = x
		}
	}
	var has bool
	if t == nil && isAsleep(a) {
		// one magpie saw it give instructions, MCP servers or skills a
		// place to is recorded, and given them when the distro next runs
		// (Woken)
		if sh := shapeOf(a); sh != nil && (kind == "instructions" && sh.Instructions != "" || kind == "mcp" && sh.MCP != "" || kind == "skills" && sh.Skills != "") {
			return a.ID, nil
		}
		return "", fmt.Errorf("WSL %s isn't running: start it, and %s can be given %s", a.WSL, a.Name, what)
	}
	if t != nil {
		switch kind {
		case "instructions":
			has = t.Instructions != ""
		case "mcp":
			has = t.MCP != nil
		case "skills":
			has = t.Skills != ""
		}
	}
	if !has {
		return "", fmt.Errorf("%s%s", noPlace(a, kind, what), takenBy(kind, what))
	}
	return a.ID, nil
}

// noPlace says why an agent can't be given kind, and where it gets it
// instead when another agent's files are what it reads (MOMO on Discord).
func noPlace(a *agent.Agent, kind, what string) string {
	switch {
	case a.ID == "openchamber":
		// OpenChamber's server reads the global AGENTS.md, skills folder
		// and opencode.json from OpenCode's config folder
		// (packages/web/server/lib/opencode/shared.js), and the OpenCode it
		// runs reads them there too
		return fmt.Sprintf("OpenChamber has no place of its own for %s: it runs OpenCode on OpenCode's config, so it has what OpenCode is given · give them to opencode", what)
	case a.ID == "claude-desktop" && kind == "instructions":
		// Desktop's chat takes its instructions in its own settings, kept
		// with the Claude account, not in a file; its Code tab is Claude
		// Code, which reads Claude Code's CLAUDE.md
		return "Claude Desktop keeps its instructions in its own settings, with your Claude account, not in a file magpie can write; its Code tab runs Claude Code, which reads Claude Code's · give them to claude"
	case a.ID == agent.DesktopTwinID && kind == "instructions":
		// as Claude Desktop, and its Code tab is Claude Code on the
		// folder Claude Magpie.app names: its own, or ~/.claude
		to := "claude"
		if iso, ok := agent.DesktopIsolatedHere(); ok && iso.Claude {
			to = "claude#" + strings.TrimPrefix(filepath.Base(iso.ClaudeDir), ".claude-")
		}
		return fmt.Sprintf("%s keeps its instructions in its own settings, not in a file magpie can write; its Code tab runs Claude Code, which reads that Claude Code's · give them to %s", a.Name, to)
	case a.Plugin != "":
		return fmt.Sprintf("%s's plugin (%s) says no place for %s: its agent.library.%s names none", a.Name, plugin.Name(a.Plugin), what, kind)
	}
	return fmt.Sprintf("%s has no user-wide place for %s that magpie knows of", a.Name, what)
}

// takenBy lists the agents here that kind can be given to.
func takenBy(kind, what string) string {
	var ids []string
	for _, t := range Targets() {
		if kind == "instructions" && t.Instructions != "" || kind == "mcp" && t.MCP != nil || kind == "skills" && t.Skills != "" {
			ids = append(ids, t.Agent.ID)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return "\n  agents here that take " + what + ": " + strings.Join(ids, ", ")
}
