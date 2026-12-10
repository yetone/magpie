package agent

// Claude Code kept in more than one config folder (CLAUDE_CONFIG_DIR, as in
// `alias claude-work='CLAUDE_CONFIG_DIR=~/.claude-work claude'`): the one
// the variable (or ~/.claude) names is the claude row; every other folder
// beside it under the home folder that is named .claude… and holds a
// Claude Code's own files is a row of its own, claude#<name> (the way omp's
// profiles are omp#<name>), with its own settings.json to connect, a model
// to pick and Check. BieJian21872 on X: only the one at the default path
// was found.

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/desktopiso"
	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// claudeDirName is the part of a folder's name after ".claude" as a row's
// name: ".claude-work" is "work", ".claude2" is "2". "" for a name that is
// no extra Claude Code folder (the file ~/.claude.json and its backups, the
// folder .claude itself, the launch file's).
func claudeDirName(base string) string {
	rest, ok := strings.CutPrefix(strings.ToLower(base), ".claude")
	if !ok || rest == "" || strings.HasPrefix(rest, ".") {
		return ""
	}
	rest = strings.Trim(rest, "-_")
	if rest == "" || rest == "launch" {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, rest)
}

// claudeDirIsClaude says whether dir holds what Claude Code itself keeps in
// a config folder: its settings.json or its sign-in file, or its projects.
// Another tool's .claude-… folder (a router's, a launcher's) has none.
func claudeDirIsClaude(dir string) bool {
	for _, f := range []string{"settings.json", ".credentials.json"} {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil && fi.Mode().IsRegular() {
			return true
		}
	}
	return isDir(filepath.Join(dir, "projects"))
}

// claudeDirAgents are the Claude Code config folders beside the claude
// row's, each an agent of its own. None while the folder has no Claude
// Code's files: a leftover is no agent.
func claudeDirAgents(home string) []*Agent {
	names, byName := claudeDirsIn(home)
	var out []*Agent
	for _, name := range names {
		dir := byName[name]
		id := "claude#" + name
		a := claudeIn(place{home: home, id: id, dir: dir})
		a.ID, a.Name = id, "Claude Code · "+name
		// the isolated Claude Desktop's Code tab's (#6459), by its app's name
		if dir == desktopIsolatedClaudeDir(home) {
			a.Name = "Claude Code · " + desktopiso.Name
		}
		// the claude row keeps the command, the names and the requests
		bin, not := a.Bin, a.binNot
		a.Aliases, a.UA, a.Bin = nil, nil, ""
		a.detect = func() bool { return claudeDirIsClaude(dir) }
		// started as the claude row's program on this folder; the isolated
		// Desktop's folder is its app's to run
		if dir != desktopIsolatedClaudeDir(home) {
			a.claudeFolder = func() (string, string) {
				found := binPast(binAt(bin), bin, not)
				if found == "" {
					return "", ""
				}
				if p, err := proc.LookPath(bin); err == nil && p == found {
					found = bin
				}
				return dir, found
			}
		}
		out = append(out, a)
	}
	return out
}

// claudeDirsIn are the Claude Code config folders beside the claude row's
// (claudeDirAgents), by name in order, and each one's folder by its name.
func claudeDirsIn(home string) ([]string, map[string]string) {
	es, err := os.ReadDir(home)
	if err != nil {
		return nil, nil
	}
	main := appdir.ClaudeDirIn(home)
	var names []string
	byName := map[string]string{}
	for _, e := range es {
		name := claudeDirName(e.Name())
		dir := filepath.Join(home, e.Name())
		if name == "" || !dirent.IsFolder(home, e) || dir == main || !claudeDirIsClaude(dir) {
			continue
		}
		if _, dup := byName[name]; dup {
			continue
		}
		byName[name] = dir
		names = append(names, name)
	}
	// with CLAUDE_CONFIG_DIR elsewhere, the default folder is one of the others
	if def := filepath.Join(home, ".claude"); def != main && isDir(def) && claudeDirIsClaude(def) {
		byName["default"] = def
		names = append(names, "default")
	}
	sort.Strings(names)
	return names, byName
}

// ClaudeFolder is how a Claude Code config folder's row (claude#<name>)
// starts: its folder, for CLAUDE_CONFIG_DIR, and the claude program the
// claude row runs, "claude" when that is the one PATH finds. Both "" for
// every other row (the claude row, the isolated Claude Desktop's folder,
// which its app runs) and with no claude found.
func (a *Agent) ClaudeFolder() (dir, bin string) {
	if a.claudeFolder == nil || a.WSL != "" {
		return "", ""
	}
	return a.claudeFolder()
}

// The answers NewClaudeFolder refuses a name with, in words the window
// translates.
var (
	ErrClaudeFolderName      = errors.New("Use lowercase letters, digits, - and _")
	ErrClaudeFolderTaken     = errors.New("That name is taken")
	ErrClaudeFolderNotClaude = errors.New("That folder is already there and isn't Claude Code's")
)

// claudeFolderName is a name NewClaudeFolder takes: what claudeDirName
// reads back from ~/.claude-<name> unchanged.
var claudeFolderName = lazyre.New(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// NewClaudeFolder makes another Claude Code config folder, ~/.claude-<name>
// (FremontDango on Discord: several Claude Code instances from magpie), so
// its row, claude#<name>, is listed at once: the folder and an empty
// settings.json, the file claudeDirIsClaude knows it by. Nothing of the
// user's ~/.claude is copied or linked: a folder's sign-in, settings and
// key are its own, and a linked settings.json would be the claude row's
// file, written for both. It answers the row's id, and created false when
// the folder is a Claude Code's already (its row is there). A name that
// is no row's name, a row magpie keeps for itself, or a folder of another
// program's is refused.
func NewClaudeFolder(name string) (id string, created bool, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false, err
	}
	return newClaudeFolderIn(home, name)
}

func newClaudeFolderIn(home, name string) (string, bool, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	base := ".claude-" + name
	dir := filepath.Join(home, base)
	// default is ~/.claude's row while CLAUDE_CONFIG_DIR names another,
	// launch is claude-magpie's, and the isolated Desktop's folder is its
	// app's
	if name == "default" || name == "launch" || dir == desktopIsolatedClaudeDir(home) {
		return "", false, ErrClaudeFolderTaken
	}
	if !claudeFolderName.MatchString(name) || claudeDirName(base) != name {
		return "", false, ErrClaudeFolderName
	}
	if filepath.Clean(appdir.ClaudeDirIn(home)) == dir {
		return "claude", false, nil
	}
	// a folder already read as this row, by this spelling or another
	// (.claude_work is claude#work too)
	if _, byName := claudeDirsIn(home); byName[name] != "" {
		return "claude#" + name, false, nil
	}
	if _, err := os.Lstat(dir); err == nil {
		if claudeDirIsClaude(dir) {
			// another spelling's row has the name (.claude_work beside it)
			return "", false, ErrClaudeFolderTaken
		}
		return "", false, ErrClaudeFolderNotClaude
	} else if !os.IsNotExist(err) {
		return "", false, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		if os.IsExist(err) {
			return "", false, ErrClaudeFolderNotClaude
		}
		return "", false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "settings.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = f.WriteString("{}\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", false, err
	}
	return "claude#" + name, true, nil
}
