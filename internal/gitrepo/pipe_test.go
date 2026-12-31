//go:build !windows

package gitrepo

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A named pipe where git keeps a file, as an unpacked archive can have one,
// is not opened: its open would never return.
func TestNoPipeIsOpenedForARepository(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config", ".git", "config")
	repotest.Pipe(t, config)
	common := filepath.Join(dir, "common", ".git", "commondir")
	repotest.Clone(t, filepath.Dir(filepath.Dir(common)), "")
	repotest.Pipe(t, common)
	repotest.Answers(t, func() {
		if o, err := Origin(config); o != "" || err == nil {
			t.Errorf("the config's remote: %q, %v; want an error", o, err)
		}
	}, config)
	repotest.Answers(t, func() {
		if _, c, err := Root(filepath.Dir(filepath.Dir(common))); err == nil {
			t.Errorf("the repository is of %q, its commondir unread; want an error", c)
		}
	}, common)
}
