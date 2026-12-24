//go:build !windows

package library

import (
	"os"
	"strconv"
	"testing"
)

// library.json has the MCP servers' env, headers and client secrets in it:
// it is its user's alone to read, one an older magpie wrote as anyone's too.
func TestLibraryFileIsItsUsers(t *testing.T) {
	sandbox(t)
	for i, when := range []string{"new", "over a 644 one"} {
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		// a change, since a save of the same library writes nothing
		l.Env = append(l.Env, &EnvVar{Name: "K" + strconv.Itoa(i), Value: "v"})
		if err := l.save(); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(path())
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, want 0600", when, st.Mode().Perm())
		}
		if err := os.Chmod(path(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
