package sessions

import (
	"database/sql"
	"os"
	"slices"
	"testing"
	"time"
)

// writtenWithinATick has read see each value written over in place in
// the SQLite database at path, as another app writes it (values of one
// length, with no spaces): a write and a read, a second write of the same
// size and a read 1s later, then a third and a read 3s later. The files'
// times are put back after each write to what the first read saw, as
// writes within one tick leave them (Linux stamps files from a clock a few
// milliseconds coarse), and sqliteStamp's clock (stampNow) is set for each
// read: at the stamp, 1s past it (still fresh), and 3s past it (settled).
// The third read must see the third write though its stamp is settled
// and the same as the second read's: that read was made fresh. In WAL mode
// (wal) the writes go to the -wal alone: the log is grown first and
// started again from its top (a checkpoint), so the writes fall inside the
// extent it had and keep its size, and the database is stamped an hour
// old, so only the -wal tells them. Nothing here waits on the real clock.
func writtenWithinATick(t *testing.T, path string, wal bool, write func(db *sql.DB, v string) error, read func() string) {
	t.Helper()
	mode := ""
	if wal {
		mode = "?_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", path+mode)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	put := func(v string) {
		t.Helper()
		if err := write(db, v); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{path}
	if wal {
		for _, v := range []string{"grown-1", "grown-2", "grown-3"} {
			put(v)
		}
		if _, err := db.Exec(`PRAGMA wal_checkpoint(RESTART)`); err != nil {
			t.Fatal(err)
		}
		files = append(files, path+"-wal")
	}
	now := time.Now()
	t.Cleanup(func() { stampNow = time.Now })
	stamp := func() {
		t.Helper()
		for _, p := range files {
			at := now
			if wal && p == path {
				at = now.Add(-time.Hour)
			}
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	sizes := func() (n []int64) {
		for _, p := range files {
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			n = append(n, fi.Size())
		}
		return n
	}
	var was []int64
	for i, step := range []struct {
		v     string
		after time.Duration
	}{{"first-written", 0}, {"again-written", time.Second}, {"third-written", 3 * time.Second}} {
		put(step.v)
		stamp()
		if i == 0 {
			was = sizes()
		} else if got := sizes(); !slices.Equal(got, was) {
			t.Fatalf("%s: sizes %v, were %v", step.v, got, was)
		}
		at := now.Add(step.after)
		stampNow = func() time.Time { return at }
		if got := read(); got != step.v {
			t.Fatalf("read %s after the stamp: %q, want %q", step.after, got, step.v)
		}
	}
}
