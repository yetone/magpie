package library

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// ctxDDL is context-mode 2.2.7's events table as its migrations leave it
// (src/core/store/schema.ts: DDL, then DDL_V8's subagent and DDL_V9's
// call_id), with its sources and meta tables.
const ctxDDL = `
CREATE TABLE IF NOT EXISTS events (
  seq            INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id     TEXT NOT NULL,
  worktree       TEXT NOT NULL,
  agent          TEXT NOT NULL,
  kind           TEXT NOT NULL CHECK (kind IN ('prompt','edit','cmd','toolerr','index','cost','decision')),
  tool           TEXT,
  key            TEXT,
  path           TEXT,
  ok             INTEGER,
  exit_code      INTEGER,
  bytes          INTEGER,
  body           TEXT,
  turn           INTEGER NOT NULL,
  sandbox_bytes  INTEGER NOT NULL DEFAULT 0,
  returned_bytes INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL,
  accessed_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_session_kind_seq ON events(session_id, kind, seq);
CREATE TABLE IF NOT EXISTS sources (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id  TEXT NOT NULL,
  worktree    TEXT NOT NULL,
  agent       TEXT NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('path','content','url')),
  label       TEXT NOT NULL,
  bytes_total INTEGER NOT NULL,
  chunk_count INTEGER NOT NULL,
  created_ts  INTEGER NOT NULL,
  created_at  TEXT NOT NULL,
  accessed_ts INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`

const ctxDDLV8V9 = `
ALTER TABLE events ADD COLUMN subagent TEXT;
ALTER TABLE events ADD COLUMN call_id TEXT;
PRAGMA user_version = 9;
`

// ctxEvent is one events row, as appendEvent writes it.
type ctxEvent struct {
	session, agent, kind, tool, sub string
	made, sent                      int64
	at                              time.Time
}

// ctxProject makes a project's context.db under root, in WAL mode as
// context-mode's own, with evs in it. The connection is left open (its
// -wal and -shm beside the file, as while context-mode runs) when open;
// closed, it is checkpointed and only the file is left.
func ctxProject(t *testing.T, root, key string, v8 bool, open bool, evs ...ctxEvent) (path string, db *sql.DB) {
	t.Helper()
	dir := filepath.Join(root, "projects", key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "context.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	ddl := "PRAGMA journal_mode = WAL;" + ctxDDL
	if v8 {
		ddl += ctxDDLV8V9
	}
	if _, err := db.Exec(ddl); err != nil {
		t.Fatal(err)
	}
	ctxAppend(t, db, v8, evs...)
	if !open {
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		return path, nil
	}
	t.Cleanup(func() { db.Close() })
	return path, db
}

func ctxAppend(t *testing.T, db *sql.DB, v8 bool, evs ...ctxEvent) {
	t.Helper()
	for _, e := range evs {
		var tool, sub any
		if e.tool != "" {
			tool = e.tool
		}
		if e.sub != "" {
			sub = e.sub
		}
		ms := e.at.UnixMilli()
		var err error
		if v8 {
			_, err = db.Exec(`INSERT INTO events(session_id, worktree, agent, kind, tool, key, path, ok, exit_code, bytes, body, turn, sandbox_bytes, returned_bytes, created_at, accessed_at, subagent, call_id) VALUES (?, '/w', ?, ?, ?, NULL, NULL, 1, NULL, ?, '', 1, ?, ?, ?, ?, ?, NULL)`,
				e.session, e.agent, e.kind, tool, e.made, e.made, e.sent, ms, ms, sub)
		} else {
			_, err = db.Exec(`INSERT INTO events(session_id, worktree, agent, kind, tool, key, path, ok, exit_code, bytes, body, turn, sandbox_bytes, returned_bytes, created_at, accessed_at) VALUES (?, '/w', ?, ?, ?, NULL, NULL, 1, NULL, ?, '', 1, ?, ?, ?, ?)`,
				e.session, e.agent, e.kind, tool, e.made, e.made, e.sent, ms, ms)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func ctxFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, filepath.ToSlash(strings.TrimPrefix(p, root)))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func ctxFreshMemo(t *testing.T) {
	t.Cleanup(func() {
		ctxStatsMemo.Lock()
		ctxStatsMemo.stamp, ctxStatsMemo.stats = "", nil
		ctxStatsMemo.Unlock()
	})
	ctxStatsMemo.Lock()
	ctxStatsMemo.stamp, ctxStatsMemo.stats = "", nil
	ctxStatsMemo.Unlock()
}

// TestCtxModeStatsCountAsCtxStats: what context-mode kept out is read
// from its own databases, every project's, counted as its ctx_stats
// counts it: a tool's calls only (no cost rows, no ctx_stats, no
// prompts), each session's agent and subagent apart, what it made less
// what it sent and never below zero. Reading leaves context-mode's folder
// as it was, running or not.
func TestCtxModeStatsCountAsCtxStats(t *testing.T) {
	h, _ := ctxHome(t, "24.15.0", func(string, []string) (string, error) { return "", nil })
	t.Setenv("CONTEXT_MODE_DATA_DIR", "")
	ctxFreshMemo(t)
	root := filepath.Join(h, ".context-mode")
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	late := time.Date(2026, 12, 2, 23, 50, 0, 0, time.Local)
	// a running project: its WAL and index beside it
	_, live := ctxProject(t, root, "a1b2c3d4e5f60718", true, true,
		ctxEvent{"s1", "claude-code", "prompt", "", "", 0, 0, day1},
		ctxEvent{"s1", "claude-code", "cmd", "ctx_execute", "", 40000, 1000, day1},
		ctxEvent{"s1", "claude-code", "cmd", "ctx_search", "", 0, 3000, day1},
		ctxEvent{"s1", "claude-code", "cmd", "ctx_batch_execute", "", 20000, 2000, day1},
		ctxEvent{"s1", "claude-code", "cost", "Bash", "", 999999, 0, day1},
		ctxEvent{"s1", "claude-code", "cmd", "ctx_stats", "", 0, 5000, day1},
		ctxEvent{"s1", "claude-code", "cmd", "ctx_execute", "explore", 10000, 500, day1.Add(time.Hour)},
		// a search alone sends more than it made: nothing kept out, not less
		ctxEvent{"s2", "codex", "cmd", "ctx_search", "", 0, 4000, day2},
	)
	// a project context-mode closed: the file alone
	ctxProject(t, root, "0f0e0d0c0b0a0908", true, false,
		ctxEvent{"s3", "claude-code", "cmd", "Bash", "", 8000, 2000, late},
	)
	// a project folder with no database yet
	os.MkdirAll(filepath.Join(root, "projects", "ffffffffffffffff"), 0o700)
	before := ctxFiles(t, root)
	if !slices.Contains(before, "/projects/a1b2c3d4e5f60718/context.db-wal") || slices.Contains(before, "/projects/0f0e0d0c0b0a0908/context.db-wal") {
		t.Fatalf("fixture: %v", before)
	}
	s, err := ReadCtxModeStats()
	if err != nil {
		t.Fatal(err)
	}
	if s.Calls != 6 || s.Produced != 78000 || s.Returned != 12500 || s.Saved != 69500 || s.Projects != 2 {
		t.Errorf("calls %d produced %d returned %d saved %d projects %d, want 6 78000 12500 69500 2", s.Calls, s.Produced, s.Returned, s.Saved, s.Projects)
	}
	if s.Last != late.UnixMilli() {
		t.Errorf("last %d, want %d", s.Last, late.UnixMilli())
	}
	if got := s.Agents["claude"]; got.Calls != 5 || got.Saved != 69500 || got.Last != late.UnixMilli() {
		t.Errorf("claude-code counted as %+v", got)
	}
	if got := s.Agents["codex"]; got.Calls != 1 || got.Saved != 0 {
		t.Errorf("codex counted as %+v", got)
	}
	if _, ok := s.Agents["claude-code"]; ok {
		t.Error("context-mode's claude-code isn't magpie's claude")
	}
	want := []CtxModeDay{{"2026-12-01", 4, 70000, 63500}, {"2026-12-02", 2, 8000, 6000}}
	if !slices.Equal(s.Days, want) {
		t.Errorf("days %+v, want %+v", s.Days, want)
	}
	if after := ctxFiles(t, root); !slices.Equal(before, after) {
		t.Errorf("reading changed context-mode's folder:\n%v\n%v", before, after)
	}

	// a new call is counted on the next read
	ctxAppend(t, live, true, ctxEvent{"s1", "claude-code", "cmd", "ctx_execute", "", 1000, 100, day2})
	s, err = ReadCtxModeStats()
	if err != nil {
		t.Fatal(err)
	}
	if s.Calls != 7 || s.Saved != 69500+900 {
		t.Errorf("after a new call: calls %d saved %d, want 7 %d", s.Calls, s.Saved, 69500+900)
	}

	// the view carries them
	v := ReadCtxMode()
	if v.StatsErr != "" || v.Stats == nil || v.Stats.Saved != 70400 {
		t.Errorf("view: stats %+v err %q", v.Stats, v.StatsErr)
	}
}

// TestCtxModeStatsUnreadableIsUnknown: one database that can't be read
// makes the count unknown, with why, never the other projects' alone or
// zero; once it reads, the count is back.
func TestCtxModeStatsUnreadableIsUnknown(t *testing.T) {
	h, _ := ctxHome(t, "24.15.0", func(string, []string) (string, error) { return "", nil })
	t.Setenv("CONTEXT_MODE_DATA_DIR", "")
	ctxFreshMemo(t)
	root := filepath.Join(h, ".context-mode")
	ctxProject(t, root, "1111111111111111", true, false,
		ctxEvent{"s1", "codex", "cmd", "ctx_execute", "", 9000, 1000, time.Now()})
	if s, err := ReadCtxModeStats(); err != nil || s.Saved != 8000 {
		t.Fatalf("good project alone: %+v %v", s, err)
	}
	bad := filepath.Join(root, "projects", "2222222222222222", "context.db")
	write(t, bad, "this is not a database, it is only text written where one goes\n")
	s, err := ReadCtxModeStats()
	if err == nil || s != nil {
		t.Fatalf("an unreadable database read as %+v", s)
	}
	if !strings.Contains(err.Error(), bad) {
		t.Errorf("the error doesn't name the database: %v", err)
	}
	v := ReadCtxMode()
	if v.Stats != nil || v.StatsErr == "" {
		t.Errorf("view with an unreadable database: stats %+v err %q", v.Stats, v.StatsErr)
	}
	b, _ := os.ReadFile(bad)
	if !strings.HasPrefix(string(b), "this is not") {
		t.Error("the unreadable database was changed")
	}
	// a database of something else's: no events to count, so unknown too
	os.Remove(bad)
	other, err := sql.Open("sqlite", bad)
	if err != nil {
		t.Fatal(err)
	}
	other.Exec("CREATE TABLE notes (x TEXT)")
	other.Close()
	if s, err := ReadCtxModeStats(); err == nil {
		t.Errorf("a database with no events read as %+v", s)
	}
	os.Remove(bad)
	if s, err := ReadCtxModeStats(); err != nil || s.Saved != 8000 {
		t.Errorf("after the bad database went: %+v %v", s, err)
	}
}

// TestCtxModeStatsNothingYet: no data folder is nothing recorded, not an
// error; context-mode's CONTEXT_MODE_DATA_DIR is where it looks when set;
// a database from before subagent (schema 7) still counts.
func TestCtxModeStatsNothingYet(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CONTEXT_MODE_DATA_DIR", "")
	ctxFreshMemo(t)
	s, err := ReadCtxModeStats()
	if err != nil || s == nil || s.Calls != 0 || s.Projects != 0 || len(s.Days) != 0 {
		t.Fatalf("no data folder: %+v %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(h, ".context-mode")); err == nil {
		t.Error("reading made context-mode's folder")
	}
	data := filepath.Join(h, "elsewhere")
	t.Setenv("CONTEXT_MODE_DATA_DIR", data)
	ctxProject(t, data, "3333333333333333", false, false,
		ctxEvent{"s1", "gemini", "cmd", "ctx_execute", "", 4000, 400, time.Now()})
	s, err = ReadCtxModeStats()
	if err != nil || s.Calls != 1 || s.Saved != 3600 || s.Agents["gemini"].Calls != 1 {
		t.Errorf("CONTEXT_MODE_DATA_DIR, schema 7: %+v %v", s, err)
	}
}
