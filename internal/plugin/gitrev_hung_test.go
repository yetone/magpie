//go:build !windows

package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// Both of a git plugin's asks of its repository, and Bun's clone of it
// (#11404), given up on, end what git started: the git-remote-http that
// asked the host, and the user's credential helper it waited on, were left
// running for good when git, or Bun, alone was killed.
func TestGitGivenUpOnLeavesNothingRunning(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	t.Run("which commit it is at", func(t *testing.T) {
		h := testenv.NewHungGit(t)
		if sha, err := lsRemote(h.GivenUpOn(t), h.URL, ""); err == nil {
			t.Fatalf("a host whose sign-in never comes named %q", sha)
		}
		h.Ended(t)
	})
	t.Run("the clone in bun's cache", func(t *testing.T) {
		t.Setenv("XDG_CACHE_HOME", t.TempDir())
		h := testenv.NewHungGit(t)
		// Bun's cache is under the test binary's HOME, so another run of
		// this test (-count) would find the clone there already
		dir := filepath.Join(installCacheDir(), "abc.git")
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		for _, args := range [][]string{{"init", "-q", "--bare", dir}, {"-C", dir, "remote", "add", "origin", h.URL}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		if err := refreshGitCache(h.GivenUpOn(t), "git+"+h.URL); err == nil {
			t.Fatal("a fetch from a host whose sign-in never comes passed")
		}
		h.Ended(t)
	})
	t.Run("bun's install", func(t *testing.T) {
		standSandbox(t, newStandNPM(t), "")
		h := testenv.NewHungGit(t)
		if err := install(h.GivenUpOn(t), "git+"+h.URL); err == nil {
			t.Fatal("an install from a host whose sign-in never comes passed")
		}
		h.Ended(t)
	})
}
