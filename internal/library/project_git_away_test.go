package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// sameFolder is whether a and b, by any name, are one folder.
func sameFolder(a, b string) bool {
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	return err == nil && err2 == nil && os.SameFile(x, y)
}

// A project someone else made can hold a .git that names a folder on their
// computer. On Windows that isn't opened: the project is in no repository
// magpie writes in, its other worktrees are the ones here, and whether git
// keeps one of its skills can't be told, which isn't no.
func TestProjectGitLeadsToNoStrangersComputer(t *testing.T) {
	sandbox(t)
	main, led := repotest.LedAway(t, t.TempDir(), "")
	for name, dir := range led {
		t.Run(name, func(t *testing.T) {
			repotest.Judged(t, true)
			g, found := gitOf(dir)
			if found && name != repotest.AwayFolder {
				t.Errorf("gitOf = %+v, looked at", g)
			}
			if err := gitKeeps(dir, ".claude/skills/x", "x"); err == nil {
				t.Error("nothing in it is git's, though that can't be told")
			}
			if name == repotest.AwayFolder {
				return // its own .git folder is as far as gitOf looks
			}
			repotest.Judged(t, false)
			if g, found := gitOf(dir); !found || !sameFolder(g.Common, filepath.Join(main, ".git")) {
				t.Errorf("elsewhere than on Windows: %+v %v", g, found)
			}
		})
	}

	here, away := filepath.Join(t.TempDir(), "here"), filepath.Join(t.TempDir(), "away")
	repotest.Worktree(t, main, here)
	repotest.Worktree(t, main, away)
	trees := filepath.Join(main, ".git", "worktrees")
	repotest.Put(t, filepath.Join(trees, "here", "gitdir"), filepath.Join(here, ".git")+"\n")
	repotest.Put(t, filepath.Join(trees, "away", "gitdir"), repotest.Away(t, away)+"/.git\n")
	for windows, want := range map[bool]int{false: 3, true: 2} {
		repotest.Judged(t, windows)
		g, found := gitOf(main)
		if tops := g.tops(); !found || len(tops) != want || !slices.Contains(tops, here) {
			t.Errorf("judged as on Windows %v: worktrees %q, want %d", windows, tops, want)
		}
	}
}
