package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"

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
	return []string{filepath.Join(d, "Cindy"), filepath.Join(d, "CindyGlobal")}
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

// cindyFilesIn are the Pi sessions in Cindy's session folders.
func cindyFilesIn(dirs []string) []file {
	if !Reads("cindy") {
		return nil
	}
	var paths []string
	for _, d := range dirs {
		more, _ := filepath.Glob(filepath.Join(d, "*.jsonl"))
		paths = append(paths, more...)
	}
	return piNamed("cindy", paths)
}
