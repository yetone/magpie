//go:build !windows

package imagemcp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A reference image that is a named pipe is refused, not waited for.
func TestReferenceOpensNoPipe(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "ref.png")
	repotest.Pipe(t, pipe)
	repotest.Answers(t, func() {
		if _, err := reference(filepath.Dir(pipe), "ref.png"); err == nil || !strings.Contains(err.Error(), "isn't a regular file") {
			t.Errorf("reference: %v", err)
		}
	}, pipe)
}
