package fasttools

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A folder whose .git names a folder on a stranger's computer: on Windows git
// isn't started in it, for it would open that. Its files are listed by
// walking it, as those of a folder outside git are.
func TestGitIsNotLedToAStrangersComputer(t *testing.T) {
	main := tree(t, map[string]string{"f.txt": "hello\n", ".gitignore": "ignored\n"})
	git(t, main, "init", "-q", "-b", "main")
	git(t, main, "add", ".")
	git(t, main, "commit", "-qm", "first")
	app := filepath.Join(t.TempDir(), "app")
	git(t, main, "worktree", "add", "-q", app)
	repotest.Put(t, filepath.Join(app, "ignored"), "")
	sub := filepath.Join(app, "src")
	repotest.Put(t, filepath.Join(sub, "ignored"), "")

	repotest.Judged(t, true)
	if out, err := gitQuery(sub, "log --oneline"); err != nil || !strings.Contains(out, "first") {
		t.Fatalf("a worktree here: %q, %v", out, err)
	}
	repotest.Put(t, filepath.Join(app, ".git"), "gitdir: "+repotest.Away(t, filepath.Join(main, ".git", "worktrees", "app"))+"\n")
	if out, err := gitQuery(sub, "log --oneline"); err == nil || strings.Contains(err.Error(), "exit status") {
		t.Errorf("git log: %q, %v", out, err)
	}
	if s := gitLine(sub); s != "" {
		t.Errorf("git status: %q", s)
	}
	if files, err := listFiles(sub); err != nil || !slices.Equal(files, []string{"ignored"}) {
		t.Errorf("listFiles = %q, %v, want the folder walked", files, err)
	}
	if out, err := gitQuery(main, "log --oneline"); err != nil || !strings.Contains(out, "first") {
		t.Errorf("the repository itself: %q, %v", out, err)
	}
}
