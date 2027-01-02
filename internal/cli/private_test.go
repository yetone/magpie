//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
)

// Every start takes magpie's own folders from the other accounts on the
// computer: ones an older magpie made could be entered by all of them. The
// cache of a first run is made for its user alone, before what first writes
// to it would make it one all of them may enter.
func TestStartKeepsFoldersPrivate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	private := func(when string) {
		t.Helper()
		for _, dir := range []string{appdir.Config(), appdir.Cache()} {
			st, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			if st.Mode().Perm() != 0o700 {
				t.Errorf("%s: %s is %v after a start, want 0700", when, dir, st.Mode().Perm())
			}
		}
	}
	if err := os.MkdirAll(appdir.Config(), 0o755); err != nil {
		t.Fatal(err)
	}
	startUp()
	private("no cache yet")
	for _, dir := range []string{appdir.Config(), appdir.Cache()} {
		if err := os.Chown(dir, -1, os.Getgid()); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	startUp()
	private("open to all")
}
