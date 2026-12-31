//go:build !windows

package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A named pipe for a settings file in a session's folder, or in one above
// it, isn't opened: it counts as one that can't be read, which may have a
// hook that answers.
func TestClaudeAskerOpensNoPipe(t *testing.T) {
	was := claudeManaged
	t.Cleanup(func() { claudeManaged = was })
	for _, at := range []string{"app/.claude/settings.json", "app/.claude/settings.local.json", ".claude/settings.json"} {
		root := t.TempDir()
		claudeManaged = func() string { return filepath.Join(root, "managed", "managed-settings.json") }
		cfg, app := filepath.Join(root, "cfg"), filepath.Join(root, "app")
		repotest.Put(t, filepath.Join(app, "go.mod"), "module app\n")
		if by := claudeAsker(cfg, app, "Bash"); by != "" {
			t.Fatalf("a folder with no settings: %q answers", by)
		}
		pipe := filepath.Join(root, filepath.FromSlash(at))
		repotest.Pipe(t, pipe)
		by := ""
		repotest.Answers(t, func() { by = claudeAsker(cfg, app, "Bash") }, pipe)
		if by != pipe {
			t.Errorf("a pipe at %s: %q answers, want the pipe", at, by)
		}
	}
}
