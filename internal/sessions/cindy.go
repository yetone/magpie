package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/yetone/magpie/internal/dirent"
)

// Cindy (a desktop app that runs Claude Code, Codex and Pi) starts Pi with
// --session-dir <its data>/pi-agent-home/sessions: Pi's SDK files,
// <time>_<session id>.jsonl, all in one folder (Cindy 0.x's
// resolvePiAgentHome, the userData folder Electron gives it). They are read
// as Pi's, as agent "cindy", which is what the gateway counts their
// requests as (Cindy's key). Before, Pi's own folder was read and Cindy's
// never, so a user running Pi in Cindy saw no session of it at all
// (ldl123292 on X). Cindy's Claude Code writes to ~/.claude, read as
// Claude Code's already.

// CindyDirs are Cindy's data folders, Cindy and CindyGlobal (its global
// build), under the user's config folder (~/Library/Application Support,
// %APPDATA%, $XDG_CONFIG_HOME or ~/.config).
func CindyDirs() []string {
	d, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	return cindyDirsIn(d)
}

// cindyDirsIn are CindyDirs under the config folder config.
func cindyDirsIn(config string) []string {
	return []string{filepath.Join(config, "Cindy"), filepath.Join(config, "CindyGlobal")}
}

func cindySessionDirs() []string {
	var out []string
	for _, d := range CindyDirs() {
		out = append(out, filepath.Join(d, "pi-agent-home", "sessions"))
	}
	return out
}

// cindyAgyDirs are the isolated agy data folders Cindy makes for its
// Antigravity ACP accounts: <Cindy data>/owners/<owner>/plugin-engine-accounts/
// _root__cindy-antigravity-acp/agy/<account>/.gemini/antigravity-cli. Each
// account keeps the same brain, conversation databases and summaries as a
// plain agy folder. sevenqcx reported #8547 after Cindy's sessions, calls and
// Memory conversations were absent.
func cindyAgyDirs() []string {
	var out []string
	for _, cindy := range CindyDirs() {
		owners := filepath.Join(cindy, "owners")
		entries, _ := os.ReadDir(owners)
		for _, owner := range entries {
			if !dirent.IsFolder(owners, owner) {
				continue
			}
			accounts := filepath.Join(
				owners,
				owner.Name(),
				"plugin-engine-accounts",
				"_root__cindy-antigravity-acp",
				"agy",
			)
			entries, _ := os.ReadDir(accounts)
			for _, account := range entries {
				if dirent.IsFolder(accounts, account) {
					out = append(out, filepath.Join(accounts, account.Name(), ".gemini", "antigravity-cli"))
				}
			}
		}
	}
	return out
}

// cindyAgyPrefix keys an isolated account's conversation ids apart from
// agy's own and every other Cindy account. The path hash stays the same
// when accounts are listed in another order, while Windows' case-insensitive
// paths name one store.
func cindyAgyPrefix(dir string) string {
	name := filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		name = strings.ToLower(name)
	}
	sum := sha256.Sum256([]byte(name))
	return "cindy-" + hex.EncodeToString(sum[:8]) + "-"
}

func cindyFiles() []file { return cindyFilesIn(cindySessionDirs()) }

// cindyFilesIn are the Pi sessions in Cindy's session folders, and those
// of the Pi subagents Cindy's Pi dispatched. Cindy runs each subagent as
// a Pi of its own, with --session-dir <pi-agent-home>/runtime/
// pi-subagent-runs/<parent session>/<run>/sessions (its pi-subagent-runs
// piSubagentRunRoot and the resume check that a task's sessionDir is
// "sessions" in a run folder), so their requests were in no folder magpie
// read (SeraphHsing on X). The parent's tool result holds the child's
// usage only in its details, which piCall doesn't count, so each request
// is counted once, in the child's file. The parent's file names no
// session id Cindy files them by, so a child is listed as a session of
// its own.
func cindyFilesIn(dirs []string) []file {
	if !Reads("cindy") {
		return nil
	}
	var paths []string
	for _, d := range dirs {
		more, _ := filepath.Glob(filepath.Join(d, "*.jsonl"))
		paths = append(paths, more...)
		runs, _ := filepath.Glob(filepath.Join(cindyRunsDir(d), "*", "*", "sessions", "*.jsonl"))
		paths = append(paths, runs...)
	}
	return piNamed("cindy", paths)
}

// cindyRunsDir is the folder of the subagent runs of the Pi whose
// sessions are in sessionDir, <pi-agent-home>/sessions.
func cindyRunsDir(sessionDir string) string {
	return filepath.Join(filepath.Dir(sessionDir), "runtime", "pi-subagent-runs")
}

// cindyCodexDirs are the Codex homes Cindy runs Codex in: <Cindy
// data>/codex-home (its getDesktopCodexHome), and one for each ChatGPT
// account Cindy signs in, <Cindy data>/codex-accounts/<sha256 of the
// owner>/<provider> (its codexAccountHome). Cindy's Codex writes its
// rollouts there, never in ~/.codex, so its Codex requests were counted
// nowhere (SeraphHsing on X).
func cindyCodexDirs() []string {
	var out []string
	for _, d := range CindyDirs() {
		out = append(out, filepath.Join(d, "codex-home"))
		accounts, _ := filepath.Glob(filepath.Join(d, "codex-accounts", "*", "*"))
		for _, a := range accounts {
			if dirOK(a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// cindyCodexFiles are the rollouts in Cindy's Codex homes, read only:
// Cindy keeps each thread's state with its rollout and recovers a moved
// one, so magpie neither deletes nor resumes them. With Cindy's sessions
// not to be read, none is listed.
func cindyCodexFiles() [][]file {
	if !Reads("cindy") {
		return nil
	}
	var out [][]file
	for _, dir := range cindyCodexDirs() {
		if !dirOK(filepath.Join(dir, "sessions")) && !dirOK(filepath.Join(dir, "archived_sessions")) {
			continue
		}
		fs := codexFilesIn(dir)
		key := "cindy-codex\x00" + dir
		s := sameFiles{last: keptFiles(key)}
		for _, f := range fs {
			f.readOnly = true
			s.add(f)
		}
		out = append(out, sameAsKept(key, &s))
	}
	return out
}

// cindyRoots are CindyDirs, each ending in a separator, as cindyOwned
// compares a path with them; lower case on Windows, whose paths aren't.
// They are asked for once for each Codex or agy session listed
// (assembleListed), so the last ones are kept until the config folder is
// another: only to be read.
func cindyRoots() []string {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	if kept := cindyRootsKept.Load(); kept != nil && kept.config == config {
		return kept.roots
	}
	var out []string
	for _, d := range cindyDirsIn(config) {
		d = filepath.Clean(d) + string(filepath.Separator)
		if runtime.GOOS == "windows" {
			d = strings.ToLower(d)
		}
		out = append(out, d)
	}
	cindyRootsKept.Store(&cindyRootsIn{config, out})
	return out
}

type cindyRootsIn struct {
	config string // the config folder they are under
	roots  []string
}

var cindyRootsKept atomic.Pointer[cindyRootsIn]

// cindyRan says a file of Codex's or agy's is one Cindy ran: a rollout of
// its Codex homes (cindyCodexDirs) or a conversation of an agy account it
// keeps for its Antigravity ACP plugin (cindyAgyDirs). Its session and
// calls are Cindy's (Session.App, cindyCalls), as Cindy's Pi's are: the
// ACP tasks Cindy gave agy were listed as Antigravity CLI's (SeraphHsing
// on X). roots are cindyRoots.
func cindyRan(roots []string, agent, path string) bool {
	if agent != "codex" && agent != "agy" || len(roots) == 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	for _, r := range roots {
		if strings.HasPrefix(path, r) {
			return true
		}
	}
	return false
}

// cindyCalls are calls, read from a file of agent at path, as Cindy's
// when Cindy ran them (cindyRan): calls itself otherwise, and a copy
// when they change, since a file's calls are shared.
func cindyCalls(roots []string, agent, path string, calls []Call) []Call {
	if !cindyRan(roots, agent, path) {
		return calls
	}
	out := slices.Clone(calls)
	for i := range out {
		out[i].Agent = "cindy"
	}
	return out
}

// contentFormat is the agent whose files' shape holds what was said in
// c: Cindy's calls are of its Codex rollouts and agy transcripts too
// (cindyCalls), read as theirs are.
func contentFormat(c Call) string {
	if c.Agent != "cindy" {
		return c.Agent
	}
	switch {
	case strings.HasPrefix(c.Msg, "agy:"):
		return "agy"
	case c.File != "" && rolloutName.MatchString(filepath.Base(c.File)):
		return "codex"
	}
	return c.Agent
}
