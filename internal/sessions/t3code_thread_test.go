package sessions

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The two tables as T3 Code makes them (its migrations 055_OrchestrationV2
// and OrchestrationV2/Foundation, d79492653).
const t3Tables = `
CREATE TABLE orchestration_v2_projection_threads (thread_id TEXT PRIMARY KEY, project_id TEXT NOT NULL, title TEXT NOT NULL,
	default_provider TEXT NOT NULL, runtime_mode TEXT NOT NULL, interaction_mode TEXT NOT NULL, active_provider_thread_id TEXT,
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, archived_at TEXT, deleted_at TEXT, payload_json TEXT NOT NULL);
CREATE TABLE orchestration_v2_projection_provider_threads (provider_thread_id TEXT PRIMARY KEY, thread_id TEXT, owner_node_id TEXT,
	provider TEXT NOT NULL, provider_session_id TEXT, status TEXT NOT NULL, first_run_ordinal INTEGER, last_run_ordinal INTEGER,
	updated_at TEXT NOT NULL, payload_json TEXT NOT NULL, driver TEXT, provider_instance_id TEXT);`

type t3Row struct{ thread, driver, native, owner, at string }

// t3Store writes T3 Code's database in dir with rows, each thread in the
// session of its first row now. It is left open, its log not folded in,
// as while T3 Code runs, until the test ends or the caller closes it.
func t3Store(t *testing.T, dir string, rows ...t3Row) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := openSQLite(filepath.Join(dir, "statev2.sqlite"), "_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(t3Tables); err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		id := fmt.Sprintf("provider-thread:%d", i)
		native := "null"
		if r.native != "" {
			native = fmt.Sprintf(`{"driver":%q,"nativeId":%q,"strength":"strong"}`, r.driver, r.native)
		}
		if _, err := db.Exec(`INSERT OR IGNORE INTO orchestration_v2_projection_threads VALUES (?, 'p', 'A thread', ?, 'full-access', 'default', ?, '', '', NULL, NULL, '{}')`, r.thread, r.driver, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO orchestration_v2_projection_provider_threads VALUES (?, ?, ?, ?, NULL, 'idle', 1, 1, ?, ?, ?, ?)`,
			id, r.thread, sql.NullString{String: r.owner, Valid: r.owner != ""}, r.driver, r.at, `{"id":"`+id+`","nativeThreadRef":`+native+`}`, r.driver, r.driver); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func t3Home(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("T3CODE_HOME", "")
	return home
}

// target_current_ on X: the id T3 Code copies for a thread is not an
// agent's session id; T3 Code's database says which session it is.
func TestT3ThreadSessions(t *testing.T) {
	home := t3Home(t)
	t3Store(t, filepath.Join(home, ".t3", "userdata"),
		t3Row{thread: "t-codex", driver: "codex", native: "0199-codex"},
		t3Row{thread: "t-claude", driver: "claudeAgent", native: "1111-claude"},
		t3Row{thread: "t-agy", driver: "antigravity", native: "agy-1"},
		t3Row{thread: "t-pi", driver: "pi", native: "/home/a_b/.pi/agent/sessions/--work_app--/2026-12-01T10-00-00-000Z_0199-pi.jsonl"},
		t3Row{thread: "t-piwin", driver: "pi", native: `C:\Users\a_b\.pi\agent\sessions\--w--\2026-12-01T10-00-00-000Z_0199-win.jsonl`},
		t3Row{thread: "t-new", driver: "codex"},
		// handed over twice, now back in the first; the latest written isn't it
		t3Row{thread: "t-moved", driver: "codex", native: "now", at: "2026-12-01"},
		t3Row{thread: "t-moved", driver: "claudeAgent", native: "older", at: "2026-12-02"},
		t3Row{thread: "t-moved", driver: "opencode", native: "ses_later", at: "2026-12-03"},
		// a subagent T3 Code keeps a session of, in its parent's thread
		t3Row{thread: "t-sub", driver: "codex", native: "main"},
		t3Row{thread: "t-sub", driver: "codex", native: "helper", owner: "node:1"},
		t3Row{thread: "t-only-sub", driver: "codex", native: "helper-2", owner: "node:2"})
	t3Store(t, filepath.Join(home, ".t3", "dev"), t3Row{thread: "t-dev", driver: "codex", native: "dev-1"})
	for thread, want := range map[string][]string{
		"t-codex":    {"codex:0199-codex"},
		"t-claude":   {"claude:1111-claude"},
		"t-agy":      {"agy:agy-1"},
		"t-pi":       {"pi:0199-pi"},
		"t-piwin":    {"pi:0199-win"},
		"t-new":      nil,
		"t-moved":    {"codex:now", "opencode:ses_later", "claude:older"},
		"t-sub":      {"codex:main"},
		"t-only-sub": {"codex:helper-2"},
		"t-dev":      {"codex:dev-1"},
		"t-none":     nil,
		"":           nil,
	} {
		if got, err := t3ThreadSessions(thread); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s is %v (%v), want %v", thread, got, err, want)
		}
	}
	if _, _, err := FindT3Thread("t-moved"); err == nil || !strings.Contains(err.Error(), "codex:now, opencode:ses_later, claude:older") {
		t.Errorf("a thread in three sessions: %v", err)
	}
	if _, _, err := FindT3Thread("t-codex"); err == nil || !strings.Contains(err.Error(), "codex:0199-codex, and no such session is here") {
		t.Errorf("a thread whose session is gone: %v", err)
	}

	// $T3CODE_HOME moves the folder
	moved := filepath.Join(home, "elsewhere")
	t3Store(t, filepath.Join(moved, "userdata"), t3Row{thread: "t-there", driver: "codex", native: "there"})
	t.Setenv("T3CODE_HOME", "~/elsewhere")
	if got, err := t3ThreadSessions("t-there"); err != nil || !slices.Equal(got, []string{"codex:there"}) {
		t.Errorf("in $T3CODE_HOME: %v (%v)", got, err)
	}
	if got, err := t3ThreadSessions("t-codex"); err != nil || got != nil {
		t.Errorf("~/.t3 was looked in with $T3CODE_HOME set: %v (%v)", got, err)
	}

	// T3 Code turned off in what magpie reads: not opened
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, All: true, Agents: map[string]bool{"t3code": false}}
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := t3ThreadSessions("t-there"); err != nil || got != nil {
		t.Errorf("with T3 Code off: %v (%v)", got, err)
	}
}

// Nothing is written in T3 Code's folder, whether it runs (its log not
// folded in yet) or not (no log: SQLite would make a -shm).
func TestT3ThreadLeavesNothingBehind(t *testing.T) {
	for _, running := range []bool{true, false} {
		t.Run(fmt.Sprint("running ", running), func(t *testing.T) {
			dir := filepath.Join(t3Home(t), ".t3", "userdata")
			db := t3Store(t, dir, t3Row{thread: "t", driver: "codex", native: "c"})
			if !running {
				db.Close()
			}
			look := func() string {
				var b strings.Builder
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					data, err := os.ReadFile(filepath.Join(dir, e.Name()))
					fi, serr := e.Info()
					if err != nil || serr != nil {
						t.Fatal(err, serr)
					}
					fmt.Fprintf(&b, "%s %d %v %x\n", e.Name(), len(data), fi.ModTime(), data)
				}
				return b.String()
			}
			before := look()
			if has := strings.Contains(before, "statev2.sqlite-wal"); has != running {
				t.Fatalf("the log is there: %v, want %v", has, running)
			}
			if got, err := t3ThreadSessions("t"); err != nil || !slices.Equal(got, []string{"codex:c"}) {
				t.Fatalf("got %v (%v)", got, err)
			}
			if look() != before {
				t.Error("T3 Code's folder changed")
			}
		})
	}
}

// A database of T3 Code's magpie can't look in says so: whether the id is
// a thread's isn't known then.
func TestT3ThreadsUnread(t *testing.T) {
	for name, write := range map[string]func(t *testing.T, dir string){
		"not a database": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "statev2.sqlite"), []byte(strings.Repeat("not a database ", 500)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"other tables": func(t *testing.T, dir string) {
			db := t3Store(t, dir)
			if _, err := db.Exec(`DROP TABLE orchestration_v2_projection_provider_threads`); err != nil {
				t.Fatal(err)
			}
		},
		"before V2": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "state.sqlite"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := t3Home(t)
			dir := filepath.Join(home, ".t3", "userdata")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, dir)
			_, found, err := FindT3Thread("t")
			if found || !errors.Is(err, ErrT3Unread) || !strings.Contains(err.Error(), dir) {
				t.Errorf("found %v, err %v; want ErrT3Unread naming the file", found, err)
			}
			// one that can be looked in answers all the same
			t3Store(t, filepath.Join(home, ".t3", "dev"), t3Row{thread: "t", driver: "codex", native: "c"})
			if got, err := t3ThreadSessions("t"); err != nil || !slices.Equal(got, []string{"codex:c"}) {
				t.Errorf("beside one that can: %v (%v)", got, err)
			}
		})
	}
	t3Home(t)
	if _, found, err := FindT3Thread("t"); found || err != nil {
		t.Errorf("with no T3 Code: found %v, err %v", found, err)
	}
}
