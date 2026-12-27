package sqlitedb

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// kept is how much the allocator holds empty.
func kept() int64 {
	mu := allocLock()
	mu.Lock()
	defer mu.Unlock()
	return reflect.ValueOf(&allocator).Elem().FieldByName("freedSize").Int()
}

// rest runs the looks out, as after minutes with nothing opened.
func rest(t *testing.T) {
	t.Helper()
	for range 20 {
		_, run := nextLook(t)
		if run == nil {
			return
		}
		run()
	}
	t.Fatal("the looks never end")
}

func store(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"create table t(id integer primary key, a text)",
		"with recursive n(i) as (select 1 union all select i+1 from n where i<20000) insert into t(id,a) select i, printf('%0300d', i*7919%20000) from n",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// sorted reads the store in an order that takes a sort, up to its first row.
func sorted(t *testing.T, path string) (*sql.DB, *sql.Rows) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("select a from t order by a, id desc")
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no rows")
	}
	return db, rows
}

// What reading databases mapped goes back to the system once they are done
// with: SQLite's allocator keeps it for ever by itself.
func TestReadsGiveTheirMemoryBack(t *testing.T) {
	path := store(t)
	rest(t)
	for range 4 {
		db, rows := sorted(t, path)
		defer db.Close()
		defer rows.Close()
		db.SetMaxOpenConns(1)
		rows.Close()
		db.Close()
	}
	if n := kept(); n < 2<<20 {
		t.Fatalf("the allocator kept %d bytes of the reads: this test needs it to keep them", n)
	}
	gap, run := nextLook(t)
	if run == nil {
		t.Fatal("no look was set by opening a database")
	}
	if gap != giveBackAfter {
		t.Fatalf("the look is %v off, want %v", gap, giveBackAfter)
	}
	run()
	if n := kept(); n != 0 {
		t.Fatalf("%d bytes are still kept after the look", n)
	}
	rest(t)
}

// A read still going at a look keeps its memory and its rows, and gives it
// back at a later one, though nothing was opened since.
func TestAReadGoingAtALookGivesItsMemoryBackLater(t *testing.T) {
	path := store(t)
	rest(t)
	db, rows := sorted(t, path)
	defer db.Close()
	defer rows.Close()
	for range 2 {
		_, run := nextLook(t)
		if run == nil {
			t.Fatal("the looks ended with a read still going")
		}
		run()
	}
	n, last := 1, ""
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		if a < last || strings.Trim(a, "0123456789") != "" || len(a) != 300 {
			t.Fatalf("row %d reads %q after %q", n, a, last)
		}
		last = a
		n++
	}
	if err := rows.Err(); err != nil || n != 20000 {
		t.Fatalf("read %d rows, %v", n, err)
	}
	rows.Close()
	db.Close()
	if kept() == 0 {
		t.Fatal("nothing is kept once the read is closed: this test needs it to be")
	}
	rest(t)
	if n := kept(); n != 0 {
		t.Fatalf("%d bytes are still kept after the looks ran out", n)
	}
}

// The looks grow apart and end when nothing is opened; an open brings them
// back to the first gap, and never sets a second one beside it.
func TestLooksEnd(t *testing.T) {
	rest(t)
	opened(nil, "")
	opened(nil, "")
	var gaps []time.Duration
	for {
		gap, run := nextLook(t)
		if run == nil {
			break
		}
		gaps = append(gaps, gap)
		if len(gaps) == 3 {
			opened(nil, "")
		}
		if len(gaps) > 20 {
			t.Fatalf("the looks never end: %v", gaps)
		}
		run()
	}
	s := time.Second
	if want := []time.Duration{30 * s, 30 * s, 60 * s, 30 * s, 60 * s, 120 * s, 240 * s}; !slices.Equal(gaps, want) {
		t.Fatalf("looks at %v, want %v", gaps, want)
	}
	opened(nil, "")
	if _, run := nextLook(t); run == nil {
		t.Fatal("an open after the looks ended set none")
	}
	lookSet.Store(false)
	openedSince.Store(false)
}
