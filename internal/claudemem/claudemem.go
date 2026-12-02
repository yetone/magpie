// Package claudemem reads the memories claude-mem (the Claude Code memory
// plugin, github.com/thedotmack/claude-mem) keeps, for the Memory page to
// import them (#8642). It only reads: claude-mem's database is opened
// read-only in place and nothing of its folder is written, moved or
// removed.
//
// claude-mem keeps one SQLite database, claude-mem.db (WAL mode), in its
// data folder: CLAUDE_MEM_DATA_DIR from the environment, else the one
// ~/.claude-mem/settings.json names, else ~/.claude-mem
// (src/shared/data-dir.ts). Its tables, as SessionStore.ts makes and
// migrates them:
//
//   - observations: what was learned in a session, one row each. Rows from
//     before v21 hold their content in text; later rows in title,
//     subtitle, narrative and facts (a JSON array of strings), with text
//     NULL. type is the mode's observation type (code mode: bugfix,
//     feature, refactor, change, discovery, decision, gotcha, pattern,
//     security_alert, security_note, sensitive).
//   - session_summaries: one or more a session: request, investigated,
//     learned, completed, next_steps, notes.
//   - sdk_sessions: the sessions, with the folder each ran in (cwd, from
//     v53) under the project's name.
//
// project is a name claude-mem made (the git root's folder name, an
// owner/repo slug, a marker folder's name), merged_into_project the one a
// later merge moved the row to. created_at_epoch is milliseconds.
// Columns came in over many versions, so each is read only when the table
// has it.
package claudemem

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	_ "github.com/yetone/magpie/internal/sqlitedb"
)

// DBName is claude-mem's database in its data folder.
const DBName = "claude-mem.db"

// Dir is claude-mem's data folder, as claude-mem itself decides it
// (resolveDataDir): CLAUDE_MEM_DATA_DIR, else the one settings.json in
// ~/.claude-mem names, else ~/.claude-mem. "" when there is no home.
func Dir() string {
	if v := appdir.Getenv("CLAUDE_MEM_DATA_DIR"); v != "" {
		return expandHome(v)
	}
	home, err := appdir.Home()
	if err != nil {
		return ""
	}
	def := filepath.Join(home, ".claude-mem")
	b, err := os.ReadFile(filepath.Join(def, "settings.json"))
	if err != nil {
		return def
	}
	var doc map[string]any
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &doc) != nil {
		return def
	}
	// the keys sit under env when env holds any CLAUDE_MEM_ key
	// (classifySettingsDocument), else at the root
	if env, ok := doc["env"].(map[string]any); ok && slices.ContainsFunc(keys(env), func(k string) bool { return strings.HasPrefix(k, "CLAUDE_MEM_") }) {
		doc = env
	}
	if v, ok := doc["CLAUDE_MEM_DATA_DIR"].(string); ok && v != "" {
		return expandHome(v)
	}
	return def
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// expandHome is claude-mem's expandHome: a leading ~ is the home folder.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`) {
		return p
	}
	home, err := appdir.Home()
	if err != nil {
		return p
	}
	return filepath.Join(home, p[1:])
}

// Find is claude-mem's database: "" with no error when there is none, an
// error when whether there is one can't be told.
func Find() (string, error) {
	d := Dir()
	if d == "" {
		return "", nil
	}
	p := filepath.Join(d, DBName)
	switch fi, err := os.Stat(p); {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	case fi.IsDir():
		return "", fmt.Errorf("%s is a folder", p)
	}
	return p, nil
}

// Observation is one row of observations, as read.
type Observation struct {
	ID        int64
	Session   string // memory_session_id
	Project   string // the project it was saved under
	Merged    string // merged_into_project, "" when not merged
	Type      string
	Text      string // the content of a row from before v21
	Title     string
	Subtitle  string
	Narrative string
	Facts     []string
	Created   time.Time
}

// Summary is one row of session_summaries, as read.
type Summary struct {
	ID        int64
	Session   string
	Project   string
	Merged    string
	Request   string
	Learned   string
	Completed string
	Notes     string
	Created   time.Time
}

// Store is what a claude-mem database holds.
type Store struct {
	Path         string
	Observations []Observation
	Summaries    []Summary
	// Folders are the folders each project's sessions ran in, newest
	// first, by project name
	Folders map[string][]string
}

// Read reads claude-mem's database at path. Any failure is an error: a
// database that can't be read is unknown, never empty.
func Read(path string) (*Store, error) {
	before := walState(path)
	s, err := read(path, before)
	// claude-mem started, or closed, while it was read: read it again the
	// way it is now
	if now := walState(path); err == nil && now != before {
		s, err = read(path, now)
	}
	return s, err
}

func read(path string, wal walFiles) (*Store, error) {
	db, done, err := openReadOnly(path, wal)
	if err != nil {
		return nil, err
	}
	defer done()
	s := &Store{Path: path, Folders: map[string][]string{}}
	cols := map[string]map[string]bool{}
	for _, t := range []string{"observations", "session_summaries", "sdk_sessions", "deleted_memory_sessions"} {
		if cols[t], err = columns(db, t); err != nil {
			return nil, err
		}
	}
	if len(cols["observations"]) == 0 {
		return nil, fmt.Errorf("%s has no observations table: not a claude-mem database", path)
	}
	gone := ""
	if len(cols["deleted_memory_sessions"]) > 0 {
		gone = " WHERE memory_session_id NOT IN (SELECT memory_session_id FROM deleted_memory_sessions)"
	}
	oc := cols["observations"]
	rows, err := db.Query(`SELECT id, ` + pick(oc, "memory_session_id") + `, ` + pick(oc, "project") + `, ` + pick(oc, "merged_into_project") + `, ` +
		pick(oc, "type") + `, ` + pick(oc, "text") + `, ` + pick(oc, "title") + `, ` + pick(oc, "subtitle") + `, ` + pick(oc, "narrative") + `, ` +
		pick(oc, "facts") + `, ` + pick(oc, "created_at") + `, ` + pickInt(oc, "created_at_epoch") + ` FROM observations` + gone + ` ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	for rows.Next() {
		var o Observation
		var facts, at string
		var epoch int64
		if err := rows.Scan(&o.ID, &o.Session, &o.Project, &o.Merged, &o.Type, &o.Text, &o.Title, &o.Subtitle, &o.Narrative, &facts, &at, &epoch); err != nil {
			rows.Close()
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		o.Facts = strList(facts)
		o.Created = when(epoch, at)
		s.Observations = append(s.Observations, o)
	}
	if err := closeRows(rows); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if sc := cols["session_summaries"]; len(sc) > 0 {
		rows, err := db.Query(`SELECT id, ` + pick(sc, "memory_session_id") + `, ` + pick(sc, "project") + `, ` + pick(sc, "merged_into_project") + `, ` +
			pick(sc, "request") + `, ` + pick(sc, "learned") + `, ` + pick(sc, "completed") + `, ` + pick(sc, "notes") + `, ` +
			pick(sc, "created_at") + `, ` + pickInt(sc, "created_at_epoch") + ` FROM session_summaries` + gone + ` ORDER BY id`)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		for rows.Next() {
			var m Summary
			var at string
			var epoch int64
			if err := rows.Scan(&m.ID, &m.Session, &m.Project, &m.Merged, &m.Request, &m.Learned, &m.Completed, &m.Notes, &at, &epoch); err != nil {
				rows.Close()
				return nil, fmt.Errorf("reading %s: %w", path, err)
			}
			m.Created = when(epoch, at)
			s.Summaries = append(s.Summaries, m)
		}
		if err := closeRows(rows); err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
	}
	// the folder a session ran in is there from v53 (cwd)
	if sc := cols["sdk_sessions"]; sc["cwd"] && sc["project"] {
		rows, err := db.Query(`SELECT project, cwd FROM sdk_sessions WHERE cwd IS NOT NULL AND cwd != '' ORDER BY ` + pickInt(sc, "started_at_epoch") + ` DESC, id DESC`)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		for rows.Next() {
			var p, cwd string
			if err := rows.Scan(&p, &cwd); err != nil {
				rows.Close()
				return nil, fmt.Errorf("reading %s: %w", path, err)
			}
			if !slices.Contains(s.Folders[p], cwd) {
				s.Folders[p] = append(s.Folders[p], cwd)
			}
		}
		if err := closeRows(rows); err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
	}
	return s, nil
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}

// walFiles is which of the files SQLite keeps beside a WAL database are
// there: the WAL itself and its shared-memory index.
type walFiles struct{ wal, shm bool }

func walState(path string) walFiles {
	_, werr := os.Stat(path + "-wal")
	_, serr := os.Stat(path + "-shm")
	return walFiles{wal: werr == nil, shm: serr == nil}
}

// openReadOnly opens the database so that nothing in claude-mem's folder
// is written or added. A read-only SQLite connection still makes the
// -wal and -shm files of a WAL database when they aren't there, so how
// it is opened follows what is there:
//
//   - no WAL: claude-mem has no connection open and everything is in the
//     database file; it is opened immutable, which takes no locks and
//     makes no file.
//   - a WAL and its index: claude-mem is running. It is opened read-only
//     and reads what claude-mem wrote last, through the index, as any
//     reader of claude-mem's does.
//   - a WAL with no index (claude-mem stopped mid-write): the database and
//     its WAL are copied to a folder of magpie's and the copy is read.
//
// done closes it and removes the copy.
func openReadOnly(path string, wal walFiles) (*sql.DB, func(), error) {
	query := "mode=ro&_pragma=busy_timeout(3000)"
	src, tmp := path, ""
	switch {
	case !wal.wal:
		query = "mode=ro&immutable=1"
	case !wal.shm:
		var err error
		if tmp, err = os.MkdirTemp("", "claude-mem-"); err != nil {
			return nil, nil, err
		}
		src = filepath.Join(tmp, DBName)
		if err = copyFile(path, src); err == nil {
			err = copyFile(path+"-wal", src+"-wal")
		}
		if err != nil {
			os.RemoveAll(tmp)
			return nil, nil, fmt.Errorf("can't copy %s to read it: %w", path, err)
		}
		query = "_pragma=busy_timeout(3000)"
	}
	p := filepath.ToSlash(src)
	if len(p) >= 2 && p[1] == ':' {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: query}
	done := func() {
		if tmp != "" {
			os.RemoveAll(tmp)
		}
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		done()
		return nil, nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		done()
		return nil, nil, fmt.Errorf("can't open %s: %w", path, err)
	}
	return db, func() { db.Close(); done() }, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// columns are the table's columns, none when there is no such table.
func columns(db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, fmt.Errorf("reading %s's columns: %w", table, err)
	}
	out := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		out[n] = true
	}
	return out, closeRows(rows)
}

// pick is the column as text, ” where the table doesn't have it or the
// row holds NULL.
func pick(cols map[string]bool, c string) string {
	if !cols[c] {
		return "''"
	}
	return "COALESCE(CAST(" + c + " AS TEXT), '')"
}

func pickInt(cols map[string]bool, c string) string {
	if !cols[c] {
		return "0"
	}
	return "COALESCE(" + c + ", 0)"
}

// strList is a JSON array of strings, as claude-mem writes facts; text
// that isn't one is one item.
func strList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || s == "[]" {
		return nil
	}
	var out []string
	if json.Unmarshal([]byte(s), &out) != nil {
		return []string{s}
	}
	return slices.DeleteFunc(out, func(x string) bool { return strings.TrimSpace(x) == "" })
}

// when is a row's time: created_at_epoch, milliseconds (seconds when it is
// too small to be), else created_at.
func when(epoch int64, at string) time.Time {
	switch {
	case epoch > 1e11:
		return time.UnixMilli(epoch).UTC()
	case epoch > 0:
		return time.Unix(epoch, 0).UTC()
	}
	for _, l := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(l, at); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
