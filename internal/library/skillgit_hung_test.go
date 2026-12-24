//go:build !windows

package library

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A git given up on ends with what it started: the git-remote-http that
// asked the host, and the user's credential helper it waited on, were left
// running for good when git alone was killed (on Windows proc.CommandContext
// ends them, TestContextEndKillsWhatTheCommandStarted there).
func TestGitGivenUpOnLeavesNothingRunning(t *testing.T) {
	git := realGit
	if git == "" {
		t.Skip("git isn't installed")
	}
	sandbox(t)
	h := testenv.NewHungGit(t)
	src := Source{Repo: h.URL}
	if _, err := runGit(h.GivenUpOn(t), git, gitEnv(git), t.TempDir(), src, "ls-remote", "--", h.URL, "HEAD"); err == nil {
		t.Fatal("asking a host whose sign-in never comes passed")
	}
	h.Ended(t)
}
