package provider

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// The folder a request names is here, and its .git names one on a
// stranger's computer: on Windows that isn't opened. Whether the folder is in
// a repository is unknown then, and OpenCode's project is one without a
// remote.
func TestNoGitLeadsToAStrangersComputer(t *testing.T) {
	main, led := repotest.LedAway(t, t.TempDir(), "https://github.com/acme/app.git")
	remotes := sha1Hex("git-remote:github.com/acme/app")
	for name, dir := range led {
		t.Run(name, func(t *testing.T) {
			sub := filepath.Join(dir, "src")
			repotest.Put(t, filepath.Join(sub, "x"), "")
			for _, windows := range []bool{false, true} {
				repotest.Judged(t, windows)
				want := map[bool]string{false: "yes", true: ""}[windows]
				if got := GitOnDisk(sub); got != want {
					t.Errorf("judged as on Windows %v: GitOnDisk = %q, want %q", windows, got, want)
				}
				if name == repotest.AwayFolder {
					continue // OpenCode reads no commondir there
				}
				if got := OpenCodeProject(sub); (got == remotes) == windows {
					t.Errorf("judged as on Windows %v: project %q (the remote's is %q)", windows, got, remotes)
				}
			}
		})
	}
	repotest.Judged(t, true)
	if got := GitOnDisk(main); got != "yes" {
		t.Errorf("the repository itself: %q", got)
	}
	tree := filepath.Join(t.TempDir(), "tree")
	repotest.Worktree(t, main, tree)
	if got := GitOnDisk(tree); got != "yes" {
		t.Errorf("a worktree here: %q", got)
	}
	if got := OpenCodeProject(tree); got != remotes {
		t.Errorf("a worktree here: project %q, want %q", got, remotes)
	}
}
