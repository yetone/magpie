package sessions

// A Claude Code session is kept under the config folder it was made with
// (CLAUDE_CONFIG_DIR: ~/.claude, ~/.claude-work, Claude Magpie's
// ~/.claude-magpie-desktop, a magpie account's), and `claude --resume
// <id>` looks for it only there (baranwang on X: v0.1.6371's line for a
// session of `CLAUDE_CONFIG_DIR=~/.claude-magpie-desktop claude` answered
// "No conversation found with session ID"). So a line that picks one up
// names its folder, for plain claude and claude-magpie alike: claude-magpie
// hands claude the shell's environment, and its --settings go over that
// folder's own. `codex resume <id>` the same, in its CODEX_HOME.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// claudeFolderOf is the Claude Code config folder a session file at path
// is kept in: the folder holding the projects folder above it
// (<dir>/projects/<project>/<id>.jsonl, or deeper: eachCCFile). "" for a
// path under none.
func claudeFolderOf(path string) string {
	if path == "" {
		return ""
	}
	d := filepath.Dir(path)
	for range 2*ccMaxDepth + 2 {
		up := filepath.Dir(d)
		if up == d {
			break
		}
		if filepath.Base(up) == "projects" {
			return filepath.Dir(up)
		}
		d = up
	}
	return ""
}

// claudeResumeFolder is the folder a line resuming the Claude Code session
// at path sets CLAUDE_CONFIG_DIR to, "" when claude finds it by itself:
// kept in ~/.claude, claude's own folder with the variable unset, while
// magpie reads Claude Code there too (no CLAUDE_CONFIG_DIR in its own
// environment, which the user's shell likely shares). With the variable
// set to another folder, ~/.claude is named as well.
func claudeResumeFolder(path string) string {
	dir := claudeFolderOf(path)
	if dir == "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		own := filepath.Join(home, ".claude")
		if sameName(dir, own) && sameName(ClaudeDir(), own) {
			return ""
		}
	}
	return dir
}

// codexResumeFolder is the CODEX_HOME a line resuming the Codex session
// at path sets, "" when codex finds it by itself: `codex resume <id>`
// looks in its own home's sessions only, so a session of ~/.codex-work
// (CodexDirs) is resumed there, as claudeResumeFolder.
func codexResumeFolder(path string) string {
	dir := ""
	if path != "" {
		dir = codexHomeOf(path)
	}
	if dir == "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		own := filepath.Join(home, ".codex")
		if sameName(dir, own) && sameName(CodexDir(), own) {
			return ""
		}
	}
	return dir
}

// sameName says a and b name one folder, as the system compares names.
func sameName(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// ClaudeFolderLine starts claude, bin, on the Claude Code config folder
// dir, as the user would type it in goos's terminal: the folder under the
// home folder by ~ (POSIX) or $HOME (PowerShell), any other quoted, and
// bin as it is when it is a plain name.
func ClaudeFolderLine(dir, bin, home, goos string) string {
	return folderLine("CLAUDE_CONFIG_DIR", dir, bin, home, goos)
}

// folderLine starts bin with the variable name set to the folder dir, as
// ClaudeFolderLine does.
func folderLine(name, dir, bin, home, goos string) string {
	if goos == "windows" {
		at := proc.PowerShellQuote(dir)
		if rel, ok := underHome(dir, home, `\`); ok {
			at = `"$HOME\` + rel + `"`
		}
		run := bin
		if !plainBin.MatchString(bin) {
			run = "& " + proc.PowerShellQuote(bin)
		}
		return "$env:" + name + "=" + at + "; " + run
	}
	at := proc.ShellQuote(dir)
	if rel, ok := underHome(dir, home, "/"); ok {
		at = "~/" + rel
	}
	if !plainBin.MatchString(bin) {
		bin = proc.ShellQuote(bin)
	}
	return name + "=" + at + " " + bin
}

// underHome is dir's name in home when dir is a folder right in it whose
// name needs no quoting, sep the system's separator.
func underHome(dir, home, sep string) (string, bool) {
	if home == "" || !strings.HasPrefix(dir, strings.TrimSuffix(home, sep)+sep) {
		return "", false
	}
	rel := dir[len(strings.TrimSuffix(home, sep)+sep):]
	return rel, plainName.MatchString(rel)
}

// plainName is a file name every shell takes unquoted, after ~/ too.
var plainName = lazyre.New(`^[A-Za-z0-9._-]+$`)

// plainBin is a command name every shell runs unquoted.
var plainBin = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
