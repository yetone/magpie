package gateway

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A folder whose .git, or the git folder that names, leads to a stranger's
// computer is a checkout of its own on Windows: what is there isn't opened,
// and what the user trusts there isn't trusted here.
func TestClaudeTrustFollowsNoGitToAStrangersComputer(t *testing.T) {
	root := evalSymlinks(t.TempDir())
	main := filepath.Join(root, "main")
	repotest.Clone(t, main, "")
	trees := filepath.Join(main, ".git", "worktrees")
	lay := func(name string) string {
		dir := filepath.Join(root, name)
		repotest.Worktree(t, main, dir)
		repotest.Put(t, filepath.Join(trees, name, "gitdir"), filepath.Join(dir, ".git")+"\n")
		return dir
	}
	plain := lay("plain")
	for _, windows := range []bool{false, true} {
		repotest.Judged(t, windows)
		if got := claudeMainCheckout(plain); got != main {
			t.Errorf("judged as on Windows %v: a worktree here is of %q, want %q", windows, got, main)
		}
	}
	for name, away := range map[string]func(dir string){
		"file": func(dir string) {
			repotest.Put(t, filepath.Join(dir, ".git"), "gitdir: "+repotest.Away(t, filepath.Join(trees, "file"))+"\n")
		},
		"commondir": func(string) {
			repotest.Put(t, filepath.Join(trees, "commondir", "commondir"), repotest.Away(t, filepath.Join(main, ".git"))+"\n")
		},
		"gitdir": func(dir string) {
			repotest.Put(t, filepath.Join(trees, "gitdir", "gitdir"), repotest.Away(t, filepath.Join(dir, ".git"))+"\n")
		},
	} {
		dir := lay(name)
		away(dir)
		repotest.Judged(t, true)
		if got := claudeMainCheckout(dir); got != dir {
			t.Errorf("%s: a checkout of %q, looked at", name, got)
		}
	}
}
