package provider

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/gitdir"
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
// (gitdir.At).
func GitAt(path string) (git, common string, err error) { return gitdir.At(path) }

// GitFile reads one of git's small files in a folder somebody else may have
// made, and nothing that isn't a file (gitdir.File).
func GitFile(path string) ([]byte, error) { return gitdir.File(path) }
