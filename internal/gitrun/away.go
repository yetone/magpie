package gitrun

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/uncpath"
)

// mostFiles is how many files a repository's config may be spread over, and
// how many object folders it may borrow from, for magpie to follow them.
const mostFiles = 50

// configLedAway is uncpath.LedAway for the files the config of dir's
// repository names (core.worktree, include.path, core.excludesFile) and the
// folders it borrows objects from: git opens them on its own, and Windows
// signs in to the computer such a path names.
func configLedAway(ctx context.Context, git, dir string, env []string) string {
	if uncpath.GOOS != "windows" {
		return ""
	}
	own, common, why := uncpath.GitFolders(dir)
	if own == "" {
		return why
	}
	var all []setting
	files, seen := []string{filepath.Join(common, "config"), filepath.Join(own, "config.worktree")}, map[string]bool{}
	for len(files) > 0 {
		f := files[0]
		if files = files[1:]; seen[f] {
			continue
		}
		if _, err := os.Stat(f); err != nil {
			continue
		}
		if seen[f] = true; len(seen) > mostFiles {
			return "doesn't follow a git config spread over so many files"
		}
		// git reads the file as text here: not as this folder's config, and
		// without what it includes
		cmd := proc.CommandContext(ctx, git, "config", "--file", f, "--no-includes", "--list", "-z")
		cmd.Dir, cmd.Env = os.TempDir(), env
		out, err := proc.OutputOf(cmd)
		if err != nil {
			return "couldn't read " + f
		}
		for _, s := range settingsIn(out, false) {
			if section, _, name := split(s.key); (section == "include" || section == "includeif") && name == "path" {
				p, gits := pathIn(s.value)
				if why := uncpath.LedAway(p, dir); why != "" {
					return why
				}
				if gits { // git says where that is, and it may lead back here
					return "doesn't follow a git config that includes a file by git's own folder"
				}
				files = append(files, from(p, filepath.Dir(f)))
			}
			all = append(all, s)
		}
	}
	partial := false
	for _, s := range all {
		_, _, name := split(s.key)
		partial = partial || name == "promisor" || name == "partialclone"
	}
	for _, s := range all {
		if !partial && address(s.key) {
			continue // only fetching opens it
		}
		if p, _ := pathIn(s.value); p != "" {
			if why := uncpath.LedAway(p, dir); why != "" {
				return why
			}
		}
	}
	return objectsLedAway(filepath.Join(common, "objects"), dir)
}

// pathIn is the path git takes a setting's value for, without what git reads
// before one. gits is whether it is one in the folder git is installed in;
// a whole path behind that mark is taken as it is.
func pathIn(value string) (p string, gits bool) {
	p = strings.TrimPrefix(value, ":(optional)")
	rest, marked := strings.CutPrefix(p, "%(prefix)/")
	if !marked {
		return p, false
	}
	whole := rest != "" && (rest[0] == '/' || rest[0] == '\\') || len(rest) > 1 && rest[1] == ':'
	return rest, !whole
}

// address says whether a setting is where a remote is, rather than a file's
// path.
func address(key string) bool {
	section, sub, name := split(key)
	switch section {
	case "url":
		return true
	case "remote", "submodule":
		return sub != "" && (name == "url" || name == "pushurl")
	case "branch":
		return name == "remote" || name == "pushremote"
	}
	return false
}

// objectsLedAway is LedAway for the folders that objects borrows from, and
// those that they do.
func objectsLedAway(objects, dir string) string {
	folders, seen := []string{objects}, map[string]bool{}
	for len(folders) > 0 {
		o := folders[0]
		if folders = folders[1:]; seen[o] {
			continue
		}
		if seen[o] = true; len(seen) > mostFiles {
			return "doesn't follow a repository that borrows from so many others"
		}
		b, err := os.ReadFile(filepath.Join(o, "info", "alternates"))
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if l == "" || l[0] == '#' {
				continue
			}
			if l[0] == '"' {
				if u, err := strconv.Unquote(strings.TrimSuffix(l, "\r")); err == nil {
					l = u
				}
			}
			if why := uncpath.LedAway(l, dir); why != "" {
				return why
			}
			folders = append(folders, from(l, o))
		}
	}
	return ""
}

// from is the path p as a file in the folder dir names it.
func from(p, dir string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	if p = filepath.FromSlash(p); filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if p != "" && os.IsPathSeparator(p[0]) { // \folder, on the drive in use
		return filepath.VolumeName(dir) + p
	}
	return filepath.Join(dir, p)
}
