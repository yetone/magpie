//go:build !windows

package sqlitedb

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// A database of magpie's own is its user's alone to read from its first
// write on, and so are the files SQLite keeps beside it, where that write
// is: they were made with the mode a new database has.
func TestKeepPrivate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "own.db")
	beside := []string{p, p + "-wal", p + "-shm"}
	for _, at := range []string{"made anew", "left open to all by another version"} {
		KeepPrivate(p)
		db, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS said(words TEXT); INSERT INTO said VALUES('what was said')`); err != nil {
			t.Fatal(err)
		}
		for _, f := range beside {
			st, err := os.Stat(f)
			if err != nil {
				t.Fatalf("%s: %v", at, err)
			}
			if m := st.Mode().Perm(); m != 0o600 {
				t.Errorf("%s: %s is %o, want 600", at, filepath.Base(f), m)
			}
			// as one is that its magpie was ended on
			if err := os.Chmod(f, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { db.Close() })
	}
	var n int
	db, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT count(*) FROM said`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d rows, %v, want the 2 written", n, err)
	}
}
