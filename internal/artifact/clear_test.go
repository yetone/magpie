package artifact

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// clearable is an artifact with one document in its database.
func clearable(t *testing.T, secret string) (string, *DB) {
	t.Helper()
	dir := t.TempDir()
	orig := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() {
		CloseDBs()
		Dir = orig
	})
	a, err := PublishPage(Publish{Title: "Board", Page: []byte("<title>Board</title>"), Capabilities: Capabilities{"db": json.RawMessage(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(a.ID, 0, Viewer{ID: "u_test", Level: LevelOwner})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("items/one", map[string]any{"name": secret}); err != nil {
		t.Fatal(err)
	}
	return a.ID, db
}

// `magpie artifacts clear` runs beside a gateway that has the database open:
// that one must stop serving the documents too, and what it writes next must
// be kept.
func TestClearDataReachesAnotherProcess(t *testing.T) {
	id, _ := clearable(t, "Alpha")
	other, err := sql.Open("sqlite", filepath.Join(folder(id), dataName))
	if err != nil {
		t.Fatal(err)
	}
	other.SetMaxOpenConns(1)
	defer other.Close()
	count := func() (n int) {
		t.Helper()
		if err := other.QueryRow(`SELECT count(*) FROM docs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(); n != 1 {
		t.Fatalf("the other process reads %d documents before the clear, want 1", n)
	}
	if err := ClearData(id); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Errorf("the other process still reads %d documents after the clear", n)
	}
	if _, err := other.Exec(`INSERT INTO docs(path, coll, body, version, updated) VALUES('items/two', 'items', '{}', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(id, 0, Viewer{ID: "u_test", Level: LevelOwner})
	if err != nil {
		t.Fatal(err)
	}
	if doc, err := db.Get("items/two"); err != nil || doc == nil {
		t.Errorf("what the other process wrote after the clear is lost: %+v, %v", doc, err)
	}
}

// The files hold nothing of the documents cleared.
func TestClearDataLeavesNoTrace(t *testing.T) {
	secret := "zebra-quartz-4417"
	id, db := clearable(t, secret)
	if err := ClearData(id); err != nil {
		t.Fatal(err)
	}
	if st, err := StorageStats(id); err != nil || st.DBDocs != 0 || st.DBBytes != 0 {
		t.Errorf("after the clear: %+v, %v", st, err)
	}
	for _, name := range []string{dataName, dataName + "-wal"} {
		b, err := os.ReadFile(filepath.Join(folder(id), name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("%s still holds the document's text", name)
		}
	}
	if err := db.Set("items/two", map[string]any{"name": "Beta"}); err != nil {
		t.Errorf("a write after the clear: %v", err)
	}
}

// A file SQLite can't read is removed, so the page can start again.
func TestClearDataOfABrokenFile(t *testing.T) {
	id, _ := clearable(t, "Alpha")
	CloseDBs()
	p := filepath.Join(folder(id), dataName)
	os.Remove(p + "-wal")
	os.Remove(p + "-shm")
	if err := os.WriteFile(p, bytes.Repeat([]byte("not a database "), 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ClearData(id); err != nil {
		t.Fatal(err)
	}
	db, err := OpenDB(id, 0, Viewer{ID: "u_test", Level: LevelOwner})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set("items/one", map[string]any{"name": "Beta"}); err != nil {
		t.Errorf("a write after the clear: %v", err)
	}
}
