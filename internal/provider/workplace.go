package provider

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/uncpath"
)

// gitSaidRe is whether the agent's folder is in a git repository, as the
// agent says it beside the folder: Claude Code's " - Is a git repository:
// false" (2.1.296; "Is directory a git repo: Yes" before), OpenCode's
// "  Is directory a git repo: yes".
var gitSaidRe = lazyre.New(`(?mi)^\s*(?:- )?Is (?:a git repository|directory a git repo): (true|false|yes|no)\s*$`)

// GitSaid is the last "yes" or "no" an agent's text says of its folder
// being in a git repository, "" when it says neither.
func GitSaid(text string) string {
	m := gitSaidRe.FindAllStringSubmatch(text, -1)
	if len(m) == 0 {
		return ""
	}
	switch strings.ToLower(m[len(m)-1][1]) {
	case "true", "yes":
		return "yes"
	}
	return "no"
}

// branchSaidRe is a git status or a branch an agent's own text carries:
// Claude Code's "gitStatus: …" with its "Current branch: main".
var branchSaidRe = lazyre.New(`(?mi)^\s*(?:[-*]\s*)?(?:gitStatus:|(?:Current|Git) branch: *\S)`)

// BranchSaid says whether an agent's text carries its repository's status
// or branch, which only a folder in one has.
func BranchSaid(text string) bool { return branchSaidRe.MatchString(text) }

// systemSaidRe is the system an agent works on, as it says it: "Platform:
// darwin" (Claude Code, OpenCode), "OS Version: Darwin 25.2.0", "OS:" or
// "Operating System:".
var systemSaidRe = lazyre.New(`(?mi)^\s*(?:[-*]\s*)?(Platform|OS|OS Version|Operating System): *(\S+)`)

// SystemSaid is the system an agent's text says it works on, as Node names
// it (darwin, linux, win32, …), "" when it says none known: the last
// Platform that is one of Node's names, else the last of the other forms.
func SystemSaid(text string) string {
	platform, other := "", ""
	for _, m := range systemSaidRe.FindAllStringSubmatch(text, -1) {
		v := strings.ToLower(strings.TrimRight(m[2], ".,;"))
		if strings.EqualFold(m[1], "Platform") {
			switch v {
			case "darwin", "linux", "win32", "freebsd", "openbsd", "sunos", "aix", "android":
				platform = v
				continue
			}
		}
		switch {
		case strings.HasPrefix(v, "darwin"), strings.HasPrefix(v, "mac"), strings.HasPrefix(v, "osx"):
			other = "darwin"
		case strings.HasPrefix(v, "win"):
			other = "win32"
		case strings.HasPrefix(v, "linux"), strings.HasPrefix(v, "ubuntu"), strings.HasPrefix(v, "debian"):
			other = "linux"
		}
	}
	if platform != "" {
		return platform
	}
	return other
}

// GitOnDisk says whether dir, a folder on this computer, is in a git
// repository as git finds one from there: the nearest .git in it or in a
// folder above it that git takes (GitAt). A .git folder git doesn't take,
// an empty one say, is passed over as git passes it over, so an empty
// /tmp/.git doesn't make every folder under /tmp a repository (#3675).
// "" when dir isn't a folder here (an agent on another computer, through
// a shared magpie) or a .git on the way can't be read (another user's,
// through a shared magpie): unknown, never "no". So is a folder on a
// stranger's computer, which isn't looked at: dir is what a request says,
// and Windows would send that computer the user's sign-in.
func GitOnDisk(dir string) string {
	if !filepath.IsAbs(dir) || uncpath.Refusal(dir) != "" {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	for d := filepath.Clean(dir); ; {
		git, _, err := GitAt(filepath.Join(d, ".git"))
		if err != nil {
			return ""
		}
		if git != "" {
			return git
		}
		up := filepath.Dir(d)
		if up == d {
			return "no"
		}
		d = up
	}
}

// GitAt is what the .git at path is to git's own search for a repository
// (repo_discovery_find_dir in git 2.56's setup.c): "yes" for a folder git
// takes for a repository (gitDir), or a file naming one ("gitdir: …", as
// a linked worktree's or a submodule's is), with the folder that holds
// the repository's config, objects and refs; "no" for any other file,
// where git stops with "not a git repository"; "" for nothing to go by,
// no .git or a folder git passes over. An error is a .git it couldn't
// read, or one that leads to a stranger's computer (uncpath.LedAway).
func GitAt(path string) (git, common string, err error) {
	fi, err := os.Stat(path)
	if absent(err) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if fi.IsDir() {
		if common, err = gitDir(path); common == "" {
			return "", "", err
		}
		return "yes", common, nil
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return "no", "", nil
	}
	b, err := GitFile(path)
	if err != nil {
		return "", "", err
	}
	to, ok := strings.CutPrefix(strings.TrimRight(string(b), "\r\n"), "gitdir: ")
	if !ok || to == "" {
		return "no", "", nil
	}
	if why := uncpath.LedAway(to, path); why != "" {
		return "", "", fmt.Errorf("%s: magpie %s", path, why)
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(path), to)
	}
	switch common, err = gitDir(to); {
	case err != nil:
		return "", "", err
	case common == "":
		return "no", "", nil
	}
	return "yes", common, nil
}

// gitFileMost is the longest file of git's own that GitFile reads: the ones
// magpie looks in are a line or a few KB.
const gitFileMost = 4 << 20

// GitFile reads one of git's small files in a folder somebody else may have
// made, and nothing that isn't a file: opening a pipe, which an archive can
// carry, waits for ever for somebody to write in it, and a link to a device
// has no end.
func GitFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > gitFileMost {
		return nil, fmt.Errorf("%s isn't one of git's files", path)
	}
	return os.ReadFile(path)
}

// gitDir is the folder that holds the repository dir is the git directory
// of, as git takes one (is_git_directory): a HEAD git takes (gitHead), and
// objects and refs folders in the folder its commondir names when it has
// one (a linked worktree's), else in dir. "" when git doesn't take dir for
// one.
func gitDir(dir string) (string, error) {
	if ok, err := gitHead(filepath.Join(dir, "HEAD")); !ok {
		return "", err
	}
	common := dir
	switch b, err := GitFile(filepath.Join(dir, "commondir")); {
	case err == nil:
		common = strings.TrimRight(string(b), "\r\n")
		if why := uncpath.LedAway(common, dir); why != "" {
			return "", fmt.Errorf("%s: magpie %s", filepath.Join(dir, "commondir"), why)
		}
		if !filepath.IsAbs(common) {
			common = filepath.Join(dir, common)
		}
	case !absent(err):
		return "", err
	}
	for _, sub := range []string{"objects", "refs"} {
		fi, err := os.Stat(filepath.Join(common, sub))
		if absent(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if !fi.IsDir() {
			return "", nil
		}
	}
	return common, nil
}

// gitHead is whether the HEAD at path is one git takes
// (validate_headref): a link into refs/, or a file that starts with
// "ref: refs/" or with a commit's id.
func gitHead(path string) (bool, error) {
	fi, err := os.Lstat(path)
	if absent(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		to, err := os.Readlink(path)
		return strings.HasPrefix(to, "refs/"), err
	}
	if !fi.Mode().IsRegular() {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 255))
	if err != nil {
		return false, err
	}
	if ref, ok := bytes.CutPrefix(b, []byte("ref:")); ok && bytes.HasPrefix(bytes.TrimLeft(ref, " \t\n\v\f\r"), []byte("refs/")) {
		return true, nil
	}
	if len(b) < 40 {
		return false, nil
	}
	_, err = hex.DecodeString(string(b[:40]))
	return err == nil, nil
}

// absent is whether err says a path isn't there, rather than that it
// couldn't be read.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
