//go:build !windows

package sessions

import (
	"os"
	"path/filepath"
	"testing"
)

// The index holds the words said in every session, so no other account on
// the computer may read it, nor the files SQLite keeps beside it: while it
// was first made, they were readable by all and had the words.
func TestSaidIndexIsItsUsersAlone(t *testing.T) {
	x := saidTestIndex(t, func() []saidSession { return nil })
	x.mu.Lock()
	db, err := x.opened()
	file := x.file
	x.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE written(x)`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{file, file + "-wal", file + "-shm"} {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := st.Mode().Perm(); m != 0o600 {
			t.Errorf("%s is %o, want 600", filepath.Base(f), m)
		}
	}
}
