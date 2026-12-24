//go:build !windows

package profile

import (
	"os"
	"testing"
)

// profiles.json may hold the library's setup, its MCP servers' tokens in
// it: it is its user's alone to read, one an older magpie wrote as anyone's
// too.
func TestProfilesFileIsItsUsers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, when := range []string{"new", "over a 644 one"} {
		if err := store(map[string]Profile{}); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(Path())
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, want 0600", when, st.Mode().Perm())
		}
		if err := os.Chmod(Path(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
