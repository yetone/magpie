package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A worktree whose main checkout is on a stranger's computer: on Windows the
// settings there aren't opened, and count as ones that can't be read, which
// may have a hook that answers.
func TestClaudeAskerLeavesAStrangersComputer(t *testing.T) {
	root := t.TempDir()
	was := claudeManaged
	claudeManaged = func() string { return filepath.Join(root, "managed", "managed-settings.json") }
	t.Cleanup(func() { claudeManaged = was })
	cfg, main, app := filepath.Join(root, "cfg"), filepath.Join(root, "main"), filepath.Join(root, "app")
	repotest.Clone(t, main, "")
	repotest.Worktree(t, main, app)
	git := filepath.Join(app, ".git")
	repotest.Judged(t, true)
	if by := claudeAsker(cfg, app, "Bash"); by != "" {
		t.Errorf("a main checkout here with no hook: %q answers", by)
	}
	repotest.Put(t, git, "gitdir: "+repotest.Away(t, filepath.Join(main, ".git", "worktrees", "app"))+"\n")
	if by := claudeAsker(cfg, app, "Bash"); by != git {
		t.Errorf("%q answers, want %q: the checkout it names was looked at", by, git)
	}
	repotest.Judged(t, false)
	if by := claudeAsker(cfg, app, "Bash"); by != "" {
		t.Errorf("elsewhere than on Windows: %q answers", by)
	}
}
