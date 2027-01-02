//go:build !windows

package artifact

import (
	"os"
	"path/filepath"
	"testing"
)

// A page's documents are its user's alone to read, in the files SQLite
// keeps beside data.db too.
func TestDBIsItsUsersAlone(t *testing.T) {
	a, db := withDB(t, `{"db":{}}`)
	if err := db.Set("tasks/t1", map[string]any{"title": "one"}); err != nil {
		t.Fatal(err)
	}
	for _, beside := range []string{"", "-wal", "-shm"} {
		st, err := os.Stat(filepath.Join(folder(a.ID), dataName+beside))
		if err != nil {
			t.Fatal(err)
		}
		if m := st.Mode().Perm(); m != 0o600 {
			t.Errorf("%s is %o, want 600", dataName+beside, m)
		}
	}
}
