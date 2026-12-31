//go:build !windows

package fasttools

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A session started in a folder with a named pipe for its go.mod still
// starts: the pipe is no project file.
func TestSessionOpensNoPipe(t *testing.T) {
	dir := t.TempDir()
	repotest.Put(t, filepath.Join(dir, "package.json"), `{"name":"shop"}`)
	pipe := filepath.Join(dir, "go.mod")
	repotest.Pipe(t, pipe)
	got := ""
	repotest.Answers(t, func() { got = projectLine(dir) }, pipe)
	if got == "" {
		t.Error("package.json beside it isn't read")
	}
}

// read_slices and apply_edits name a pipe as no regular file, and do the
// other files of the call.
func TestToolsOpenNoPipe(t *testing.T) {
	dir := t.TempDir()
	repotest.Put(t, filepath.Join(dir, "a.txt"), "one\n")
	pipe := filepath.Join(dir, "pipe.txt")
	repotest.Pipe(t, pipe)
	repotest.Answers(t, func() {
		out, err := call("read_slices", args(t, map[string]any{"cwd": dir, "files": []map[string]any{{"path": "pipe.txt"}, {"path": "a.txt"}}}))
		if err != nil || !strings.Contains(out, "not a regular file") || !strings.Contains(out, "1\tone") {
			t.Errorf("read_slices: %q, %v", out, err)
		}
	}, pipe)
	repotest.Answers(t, func() {
		_, err := call("apply_edits", args(t, map[string]any{"cwd": dir, "edits": []map[string]any{{"path": "pipe.txt", "old": "one", "new": "two"}}}))
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("apply_edits: %v", err)
		}
	}, pipe)
}
