package gui

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/memory"
	_ "github.com/yetone/magpie/internal/sqlitedb"
)

// The Memory tab offers claude-mem's memories when claude-mem keeps some
// (#8642): how many aren't here yet, then adds them To review; again,
// none. No store is nothing to offer; one that can't be read says why
// and is never "nothing new".
func TestClaudeMemImportRoutes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("CLAUDE_MEM_DATA_DIR", dir)
	mux := http.NewServeMux()
	memoryClaudeMemRoutes(mux)
	do := func(method string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/memory/claudemem", nil))
		var v map[string]any
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
				t.Fatalf("%s: %s", method, rec.Body)
			}
		}
		return rec.Code, v
	}

	if code, v := do("GET"); code != 200 || v["found"] != false {
		t.Fatalf("no store: %d %v", code, v)
	}
	if code, _ := do("POST"); code == 200 {
		t.Fatal("imported from no store")
	}

	p := filepath.Join(dir, "claude-mem.db")
	if err := os.WriteFile(p, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, v := do("GET"); code != 200 || v["found"] != true || v["error"] == nil || v["new"] != float64(0) {
		t.Fatalf("unreadable: %d %v", code, v)
	}
	if code, _ := do("POST"); code == 200 {
		t.Fatal("imported from an unreadable store")
	}

	os.Remove(p)
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE observations (id INTEGER PRIMARY KEY AUTOINCREMENT, memory_session_id TEXT NOT NULL, project TEXT NOT NULL, text TEXT NOT NULL, type TEXT NOT NULL, created_at TEXT NOT NULL, created_at_epoch INTEGER NOT NULL)`,
		`INSERT INTO observations (memory_session_id, project, text, type, created_at, created_at_epoch) VALUES
		 ('s1', 'widgets', 'The API answers in UTC', 'discovery', 'x', 1773480413000),
		 ('s1', 'widgets', 'Moved the cache to SQLite', 'decision', 'x', 1773480414000)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	if code, v := do("GET"); code != 200 || v["new"] != float64(2) || v["error"] != nil {
		t.Fatalf("a store: %d %v", code, v)
	}
	code, v := do("POST")
	if code != 200 || v["imported"] != float64(2) {
		t.Fatalf("import: %d %v", code, v["imported"])
	}
	ms, _, _ := memory.All()
	if len(ms) != 2 || ms[0].Origin != memory.FromImported || ms[0].Status != memory.Candidate {
		t.Fatalf("%+v", ms)
	}
	if code, v := do("GET"); code != 200 || v["new"] != float64(0) {
		t.Fatalf("after: %d %v", code, v)
	}
	if code, v := do("POST"); code != 200 || v["imported"] != float64(0) {
		t.Fatalf("again: %d %v", code, v["imported"])
	}
}
