package claudemem

import (
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files.
func TestMain(m *testing.M) { testenv.Main(m) }

// claude-mem's own schema, as SessionStore.ts makes it (v17.2.0): the
// first tables (initializeSchema), then what later migrations make of
// them (the v21 rebuild of observations and session_summaries, and the
// columns added after it).
const (
	baseSchema = `
CREATE TABLE IF NOT EXISTS schema_versions (
  id INTEGER PRIMARY KEY,
  version INTEGER UNIQUE NOT NULL,
  applied_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sdk_sessions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  content_session_id TEXT NOT NULL,
  memory_session_id TEXT UNIQUE,
  project TEXT NOT NULL,
  platform_source TEXT NOT NULL DEFAULT 'claude',
  user_prompt TEXT,
  started_at TEXT NOT NULL,
  started_at_epoch INTEGER NOT NULL,
  completed_at TEXT,
  completed_at_epoch INTEGER,
  status TEXT CHECK(status IN ('active', 'completed', 'failed')) NOT NULL DEFAULT 'active'
);
CREATE INDEX IF NOT EXISTS idx_sdk_sessions_project ON sdk_sessions(project);
CREATE TABLE IF NOT EXISTS observations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  memory_session_id TEXT NOT NULL,
  project TEXT NOT NULL,
  text TEXT NOT NULL,
  type TEXT NOT NULL,
  created_at TEXT NOT NULL,
  created_at_epoch INTEGER NOT NULL,
  FOREIGN KEY(memory_session_id) REFERENCES sdk_sessions(memory_session_id) ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_observations_project ON observations(project);
CREATE TABLE IF NOT EXISTS session_summaries (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  memory_session_id TEXT UNIQUE NOT NULL,
  project TEXT NOT NULL,
  request TEXT,
  investigated TEXT,
  learned TEXT,
  completed TEXT,
  next_steps TEXT,
  files_read TEXT,
  files_edited TEXT,
  notes TEXT,
  created_at TEXT NOT NULL,
  created_at_epoch INTEGER NOT NULL,
  FOREIGN KEY(memory_session_id) REFERENCES sdk_sessions(memory_session_id) ON DELETE CASCADE ON UPDATE CASCADE
);`

	// the v21 rebuild, then content_hash (v22), merged_into_project,
	// sdk_sessions.cwd (v53) and deleted_memory_sessions (v73)
	laterSchema = `
CREATE TABLE observations_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  memory_session_id TEXT NOT NULL,
  project TEXT NOT NULL,
  text TEXT,
  type TEXT NOT NULL,
  title TEXT,
  subtitle TEXT,
  facts TEXT,
  narrative TEXT,
  concepts TEXT,
  files_read TEXT,
  files_modified TEXT,
  prompt_number INTEGER,
  discovery_tokens INTEGER DEFAULT 0,
  created_at TEXT NOT NULL,
  created_at_epoch INTEGER NOT NULL,
  FOREIGN KEY(memory_session_id) REFERENCES sdk_sessions(memory_session_id) ON DELETE CASCADE ON UPDATE CASCADE
);
INSERT INTO observations_new (id, memory_session_id, project, text, type, created_at, created_at_epoch)
  SELECT id, memory_session_id, project, text, type, created_at, created_at_epoch FROM observations;
DROP TABLE observations;
ALTER TABLE observations_new RENAME TO observations;
CREATE TABLE session_summaries_new (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  memory_session_id TEXT NOT NULL,
  project TEXT NOT NULL,
  request TEXT,
  investigated TEXT,
  learned TEXT,
  completed TEXT,
  next_steps TEXT,
  files_read TEXT,
  files_edited TEXT,
  notes TEXT,
  prompt_number INTEGER,
  discovery_tokens INTEGER DEFAULT 0,
  created_at TEXT NOT NULL,
  created_at_epoch INTEGER NOT NULL,
  FOREIGN KEY(memory_session_id) REFERENCES sdk_sessions(memory_session_id) ON DELETE CASCADE ON UPDATE CASCADE
);
DROP TABLE session_summaries;
ALTER TABLE session_summaries_new RENAME TO session_summaries;
ALTER TABLE observations ADD COLUMN content_hash TEXT;
ALTER TABLE observations ADD COLUMN merged_into_project TEXT;
ALTER TABLE session_summaries ADD COLUMN merged_into_project TEXT;
ALTER TABLE sdk_sessions ADD COLUMN cwd TEXT;
CREATE TABLE IF NOT EXISTS deleted_memory_sessions (
  memory_session_id TEXT PRIMARY KEY,
  deleted_at_epoch_ms INTEGER NOT NULL
);`
)

// day is a time claude-mem would have stamped, in milliseconds.
var day = time.Date(2026, 3, 14, 9, 26, 53, 0, time.UTC)

func ms(d int) int64 { return day.AddDate(0, 0, d).UnixMilli() }

// makeDB writes a claude-mem database at dir/claude-mem.db, in WAL mode as
// claude-mem keeps it, with schema and then the statements, and closes it.
func makeDB(t *testing.T, dir string, schema string, stmts ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, DBName)
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range append([]string{"PRAGMA journal_mode = WAL", schema}, stmts...) {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	return p
}

// repo is a clone of github.com/acme/widgets in a folder of its own,
// with a HEAD, objects and refs as git init lays them out (provider.GitAt).
func repo(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "widgets")
	for _, sub := range []string{"objects", "refs/heads"} {
		if err := os.MkdirAll(filepath.Join(d, ".git", sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(d, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, ".git", "config"), []byte("[remote \"origin\"]\n\turl = git@github.com:acme/widgets.git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

func modern(t *testing.T, dir, cwd string) string {
	t.Helper()
	return makeDB(t, dir, baseSchema+laterSchema,
		`INSERT INTO sdk_sessions (content_session_id, memory_session_id, project, started_at, started_at_epoch, cwd) VALUES
		 ('c1', 'mem-1', 'widgets', '2026-03-14T09:26:53Z', `+itoa(ms(0))+`, '/no/such/folder/widgets'),
		 ('c2', 'mem-2', 'widgets', '2026-03-15T09:26:53Z', `+itoa(ms(1))+`, '`+cwd+`'),
		 ('c3', 'mem-3', 'scratch', '2026-03-16T09:26:53Z', `+itoa(ms(2))+`, NULL),
		 ('c4', 'mem-4', 'widgets', '2026-03-17T09:26:53Z', `+itoa(ms(3))+`, '`+cwd+`')`,
		`INSERT INTO observations (memory_session_id, project, type, title, subtitle, facts, narrative, concepts, content_hash, merged_into_project, created_at, created_at_epoch) VALUES
		 ('mem-2', 'widgets', 'decision', 'Use SQLite for the cache', 'storage', '["one file","no server"]', 'Picked SQLite over Redis: the app runs offline.', '["how-it-works"]', 'h1', NULL, '2026-03-15T10:00:00Z', `+itoa(ms(1))+`),
		 ('mem-2', 'widgets', 'bugfix', 'Fixed the login loop', NULL, '["token refresh raced the redirect"]', NULL, NULL, 'h2', NULL, '2026-03-15T11:00:00Z', `+itoa(ms(1)+3600e3)+`),
		 ('mem-3', 'scratch', 'how-it-works', 'Builds with make', 'make all builds everything', '[]', '', NULL, 'h3', NULL, '2026-03-16T10:00:00Z', `+itoa(ms(2))+`),
		 ('mem-3', 'old-name', 'gotcha', 'Port 8080 is taken by the proxy', NULL, NULL, NULL, NULL, 'h4', 'widgets', '2026-03-16T11:00:00Z', `+itoa(ms(2)+3600e3)+`),
		 ('mem-4', 'widgets', 'discovery', 'Deleted session''s finding', NULL, NULL, 'Gone with its session.', NULL, 'h5', NULL, '2026-03-17T10:00:00Z', `+itoa(ms(3))+`)`,
		`INSERT INTO session_summaries (memory_session_id, project, request, investigated, learned, completed, next_steps, notes, created_at, created_at_epoch) VALUES
		 ('mem-2', 'widgets', 'Make the cache survive restarts', 'looked at redis', 'SQLite is enough', 'Cache moved to SQLite', 'benchmark it', NULL, '2026-03-15T12:00:00Z', `+itoa(ms(1)+7200e3)+`)`,
		`INSERT INTO deleted_memory_sessions (memory_session_id, deleted_at_epoch_ms) VALUES ('mem-4', `+itoa(ms(4))+`)`,
	)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func keysOf(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

func byText(ms []*memory.Memory, prefix string) *memory.Memory {
	for _, m := range ms {
		if strings.HasPrefix(m.Text, prefix) {
			return m
		}
	}
	return nil
}

// A store of today's claude-mem is read as claude-mem keeps it: each
// observation one memory with its title first, its kind from its type,
// its time, and the project its sessions' folder is in; a summary is an
// episode; what a deleted session held is left out.
func TestMemoriesOfACurrentStore(t *testing.T) {
	cwd := repo(t)
	p := modern(t, filepath.Join(t.TempDir(), ".claude-mem"), cwd)
	s, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	ms, ps := Memories(s, nil)
	if len(ms) != 5 {
		for _, m := range ms {
			t.Log(m.Text)
		}
		t.Fatalf("%d memories, want 5 (4 observations and a summary, none of the deleted session)", len(ms))
	}
	const widgets = "project:github.com/acme/widgets"
	for _, c := range []struct {
		prefix, text, kind, scope string
		at                        time.Time
		tags                      []string
	}{
		{"Use SQLite", "Use SQLite for the cache\nPicked SQLite over Redis: the app runs offline.", memory.Episode, widgets, day.AddDate(0, 0, 1), []string{"claude-mem", "decision"}},
		{"Fixed the login", "Fixed the login loop\n- token refresh raced the redirect", memory.Episode, widgets, day.AddDate(0, 0, 1).Add(time.Hour), []string{"claude-mem", "bugfix"}},
		{"Builds with make", "Builds with make\nmake all builds everything", memory.Fact, memory.Global, day.AddDate(0, 0, 2), []string{"claude-mem", "how-it-works", "scratch"}},
		{"Port 8080", "Port 8080 is taken by the proxy", memory.Fact, widgets, day.AddDate(0, 0, 2).Add(time.Hour), []string{"claude-mem", "gotcha"}},
		{"Make the cache", "Make the cache survive restarts\nSQLite is enough\nCache moved to SQLite", memory.Episode, widgets, day.AddDate(0, 0, 1).Add(2 * time.Hour), []string{"claude-mem", "summary"}},
	} {
		m := byText(ms, c.prefix)
		if m == nil {
			t.Fatalf("no memory %q", c.prefix)
		}
		if m.Text != c.text || m.Kind != c.kind || m.Scope != c.scope || !m.Created.Equal(c.at) || !m.Updated.Equal(c.at) || !slices.Equal(m.Tags, c.tags) {
			t.Errorf("%q:\n got %q %s %s %v %v\nwant %q %s %s %v %v", c.prefix, m.Text, m.Kind, m.Scope, m.Created, m.Tags, c.text, c.kind, c.scope, c.at, c.tags)
		}
		if m.Origin != memory.FromImported || m.Status != memory.Active || len(m.Sources) != 1 || m.Sources[0].Agent != "claude-mem" || m.Sources[0].File != p {
			t.Errorf("%q: %s %s %+v", c.prefix, m.Origin, m.Status, m.Sources)
		}
	}
	if len(ps) != 1 || ps[0].Key != "github.com/acme/widgets" || ps[0].Roots[0] != cwd {
		t.Fatalf("projects %+v", ps)
	}
	// the same store read again names the same memories
	s2, _ := Read(p)
	again, _ := Memories(s2, nil)
	for i := range ms {
		if ms[i].ID != again[i].ID || !strings.HasPrefix(ms[i].ID, "m_") {
			t.Fatalf("ids %s and %s", ms[i].ID, again[i].ID)
		}
	}
}

// A store from before v21 keeps an observation's content in text, and its
// sessions no folder: a project is the one magpie knows by that name.
func TestMemoriesOfAnOldStore(t *testing.T) {
	p := makeDB(t, t.TempDir(), baseSchema,
		`INSERT INTO sdk_sessions (content_session_id, memory_session_id, project, started_at, started_at_epoch) VALUES ('c1', 'mem-1', 'widgets', 'x', `+itoa(ms(0))+`)`,
		`INSERT INTO observations (memory_session_id, project, text, type, created_at, created_at_epoch) VALUES
		 ('mem-1', 'widgets', 'The API answers in UTC', 'discovery', '2026-03-14T09:26:53.000Z', `+itoa(ms(0))+`),
		 ('mem-1', 'other', 'Releases go out on Fridays', 'change', '2026-03-14T09:26:53.000Z', 0)`,
		`INSERT INTO session_summaries (memory_session_id, project, request, created_at, created_at_epoch) VALUES ('mem-1', 'widgets', '', 'x', `+itoa(ms(0))+`)`,
	)
	s, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]*memory.Project{"github.com/acme/widgets": {Key: "github.com/acme/widgets", Name: "widgets"}}
	ms, _ := Memories(s, known)
	if len(ms) != 2 {
		t.Fatalf("%d memories, want 2 (an empty summary is none)", len(ms))
	}
	if m := byText(ms, "The API"); m == nil || m.Kind != memory.Fact || m.Scope != "project:github.com/acme/widgets" || !m.Created.Equal(day) {
		t.Fatalf("%+v", m)
	}
	// no epoch: the time it was written as text
	if m := byText(ms, "Releases"); m == nil || m.Kind != memory.Episode || m.Scope != memory.Global || !m.Created.Equal(day) || !slices.Contains(m.Tags, "other") {
		t.Fatalf("%+v", m)
	}
	// two known projects of one name: neither is guessed
	known["gitlab.com/x/widgets"] = &memory.Project{Key: "gitlab.com/x/widgets", Name: "widgets"}
	if ms, _ := Memories(s, known); byText(ms, "The API").Scope != memory.Global {
		t.Fatal("picked one of two projects named widgets")
	}
}

// A text longer than a memory holds is cut, never refused.
func TestLongObservationIsCut(t *testing.T) {
	long := strings.Repeat("长", memory.MaxText+50)
	s := &Store{Observations: []Observation{{Project: "x", Type: "discovery", Title: "T", Narrative: long, Created: day}}}
	ms, _ := Memories(s, nil)
	if len(ms) != 1 || len([]rune(ms[0].Text)) != memory.MaxText || !strings.HasSuffix(ms[0].Text, "…") {
		t.Fatalf("%d runes", len([]rune(ms[0].Text)))
	}
}

// files is every file in dir with its bytes and time. The -shm index of a
// running claude-mem's WAL is shared memory every reader of it takes its
// read lock in, so only that it is there counts.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		i, _ := e.Info()
		out[e.Name()] = string(b) + "\x00" + i.ModTime().String()
		if strings.HasSuffix(e.Name(), "-shm") {
			out[e.Name()] = ""
		}
	}
	return out
}

// Reading changes nothing of claude-mem's folder: not the database, not
// its WAL, and no file is added, whether claude-mem is stopped, running
// (its WAL open, rows in it not yet checkpointed) or stopped mid-write (a
// WAL with no index).
func TestReadLeavesTheStoreAsItWas(t *testing.T) {
	dir := t.TempDir()
	p := modern(t, dir, repo(t))
	before := files(t, dir)
	if _, err := Read(p); err != nil {
		t.Fatal(err)
	}
	if after := files(t, dir); !maps.Equal(before, after) {
		t.Fatalf("claude-mem's folder changed:\n%v\n%v", keysOf(before), keysOf(after))
	}

	// claude-mem running: its connection open, a row only in the WAL
	w, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.SetMaxOpenConns(1)
	for _, s := range []string{"PRAGMA wal_autocheckpoint = 0", `INSERT INTO observations (memory_session_id, project, type, title, created_at, created_at_epoch) VALUES ('mem-2', 'widgets', 'feature', 'Added dark mode', 'x', ` + itoa(ms(5)) + `)`} {
		if _, err := w.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	before = files(t, dir)
	s, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if ms, _ := Memories(s, nil); byText(ms, "Added dark mode") == nil {
		t.Fatal("the row in the WAL wasn't read")
	}
	if after := files(t, dir); !maps.Equal(before, after) {
		t.Fatalf("claude-mem's folder changed while it ran:\n%v\n%v", keysOf(before), keysOf(after))
	}

	// stopped mid-write: the database and its WAL, no index
	crashed := t.TempDir()
	for _, n := range []string{DBName, DBName + "-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(crashed, n), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before = files(t, crashed)
	if s, err = Read(filepath.Join(crashed, DBName)); err != nil {
		t.Fatal(err)
	}
	if ms, _ := Memories(s, nil); byText(ms, "Added dark mode") == nil {
		t.Fatal("the row in the WAL wasn't read")
	}
	if after := files(t, crashed); !maps.Equal(before, after) {
		t.Fatalf("claude-mem's folder changed after a crash:\n%v\n%v", keysOf(before), keysOf(after))
	}
}

// What can't be read is unknown, an error, never a store with nothing in
// it; no store at all is none, no error.
func TestUnreadableStoreIsAnError(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, DBName)
	if err := os.WriteFile(bad, []byte("this is not a database, it only has the name of one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := Read(bad); err == nil {
		t.Fatalf("a garbled file read as %+v", s)
	}
	other := makeDB(t, t.TempDir(), "CREATE TABLE notes (id INTEGER)")
	if s, err := Read(other); err == nil {
		t.Fatalf("another app's database read as %+v", s)
	}
	if s, err := Read(filepath.Join(dir, "gone.db")); err == nil {
		t.Fatalf("a missing database read as %+v", s)
	}
	t.Setenv("CLAUDE_MEM_DATA_DIR", filepath.Join(dir, "none"))
	if p, err := Find(); p != "" || err != nil {
		t.Fatalf("no store: %q %v", p, err)
	}
	t.Setenv("CLAUDE_MEM_DATA_DIR", dir)
	if p, err := Find(); p != bad || err != nil {
		t.Fatalf("the store: %q %v", p, err)
	}
}

// The data folder is claude-mem's: CLAUDE_MEM_DATA_DIR, else the one its
// settings.json names, at its root or under env when env holds claude-mem's
// keys, else ~/.claude-mem.
func TestDirIsClaudeMems(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	def := filepath.Join(home, ".claude-mem")
	if d := Dir(); d != def {
		t.Fatalf("no settings: %s", d)
	}
	settings := filepath.Join(def, "settings.json")
	for doc, want := range map[string]string{
		`{"CLAUDE_MEM_DATA_DIR": "~/mem"}`:                                             filepath.Join(home, "mem"),
		"\ufeff" + `{"CLAUDE_MEM_DATA_DIR": "/srv/mem"}`:                               "/srv/mem",
		`{"env": {"CLAUDE_MEM_DATA_DIR": "/srv/nested"}, "CLAUDE_MEM_DATA_DIR": "/x"}`: "/srv/nested",
		`{"env": {"PATH": "/bin"}, "CLAUDE_MEM_DATA_DIR": "/srv/flat"}`:                "/srv/flat",
		`{"CLAUDE_MEM_DATA_DIR": ""}`:                                                  def,
		`not json`:                                                                     def,
	} {
		if err := os.MkdirAll(def, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settings, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		if d := Dir(); d != filepath.FromSlash(want) && d != want {
			t.Errorf("%s: %s, want %s", doc, d, want)
		}
	}
	t.Setenv("CLAUDE_MEM_DATA_DIR", "/env/mem")
	if d := Dir(); d != "/env/mem" {
		t.Fatalf("env: %s", d)
	}
}
