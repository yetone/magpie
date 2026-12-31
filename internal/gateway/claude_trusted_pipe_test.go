//go:build !windows

package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A worktree whose git folder has a named pipe for a file is a checkout of
// its own: the pipe's open, which never returns, would hold the request.
func TestClaudeTrustOpensNoPipe(t *testing.T) {
	root := evalSymlinks(t.TempDir())
	main := filepath.Join(root, "main")
	repotest.Clone(t, main, "")
	for _, name := range []string{"commondir", "gitdir"} {
		dir := filepath.Join(root, name)
		repotest.Worktree(t, main, dir)
		own := filepath.Join(main, ".git", "worktrees", name)
		repotest.Put(t, filepath.Join(own, "gitdir"), filepath.Join(dir, ".git")+"\n")
		if got := claudeMainCheckout(dir); got != main {
			t.Fatalf("%s: the worktree is of %q, want %q", name, got, main)
		}
		pipe := filepath.Join(own, name)
		if err := os.Remove(pipe); err != nil {
			t.Fatal(err)
		}
		repotest.Pipe(t, pipe)
		repotest.Answers(t, func() {
			if got := claudeMainCheckout(dir); got != dir {
				t.Errorf("%s: a checkout of %q, want its own", name, got)
			}
		}, pipe)
	}
}

// An image to look at or to draw from that is a named pipe is refused, not
// waited for.
func TestImageFileOpensNoPipe(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "shot.png")
	repotest.Pipe(t, pipe)
	r := httptest.NewRequest(http.MethodPost, VisionMCPPath, nil)
	r.RemoteAddr = "127.0.0.1:50000"
	repotest.Answers(t, func() {
		if _, err := mcpImageSrc(r, pipe, visionMCPTool); err == nil || !strings.Contains(err.Error(), "isn't a regular file") {
			t.Errorf("a pipe for an image: %v", err)
		}
	}, pipe)
}
