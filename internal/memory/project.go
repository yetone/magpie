package memory

import (
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/gitrepo"
)

// ProjectOf is the project a folder belongs to: the git repository it is
// in, keyed by its origin remote (host/owner/repo), so every clone and
// worktree of one repository is one project; a repository with no remote
// by its main folder; a folder outside any repository by itself. nil for
// no folder.
func ProjectOf(dir string) *Project {
	dir = strings.TrimSpace(dir)
	if dir == "" || !filepath.IsAbs(dir) {
		return nil
	}
	dir = filepath.Clean(dir)
	// a .git that can't be read is taken for the repository with nothing
	// read from it
	root, common, _ := gitrepo.Root(dir)
	if root == "" {
		return &Project{Key: "dir:" + filepath.ToSlash(dir), Name: filepath.Base(dir), Roots: []string{dir}}
	}
	if u, _ := gitrepo.Origin(filepath.Join(common, "config")); u != "" {
		if key := RemoteKey(u); key != "" {
			return &Project{Key: key, Name: gitrepo.Name(key), Roots: []string{root}}
		}
	}
	// a repository with no remote is its main checkout's folder: a
	// worktree's common git folder is <main>/.git
	main := root
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	return &Project{Key: "dir:" + filepath.ToSlash(main), Name: filepath.Base(main), Roots: []string{root}}
}

// RemoteKey is a git remote's address as a project key (gitrepo.RemoteKey).
func RemoteKey(u string) string { return gitrepo.RemoteKey(u) }

// ScopeOf is the scope of a project's memories.
func ScopeOf(p *Project) string {
	if p == nil || p.Key == "" {
		return ""
	}
	return "project:" + p.Key
}
