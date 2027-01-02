package artifact

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/sqlitedb"
)

// The db capability (docs/subsystems/artifacts.md, "Page runtime"): each
// artifact's own store of JSON documents at slash-separated paths, as
// claude.ai's db capability keeps them, so a page written for it runs
// here. It is data.db in the artifact's folder, beside its versions:
// made at the first write, kept across versions, and gone with the
// artifact. The page reaches it as its viewer; an agent, through
// artifact_data, reaches all of it.

const (
	dataName = "data.db"
	// the limits claude.ai's store holds a page to
	maxDocBytes  = 256 << 10
	maxDocDepth  = 32
	maxSegments  = 16
	maxSegBytes  = 200
	maxPathBytes = 1000
	maxFilters   = 10
	maxInValues  = 30
	maxLimit     = 1000
	// leases are clamped to these
	minLease, maxLease, defaultLease = time.Second, 10 * time.Minute, 30 * time.Second
)

// how many documents, and bytes of them, a store holds at most; a test
// lowers them
var (
	maxDocs      int64 = 25000
	maxDataBytes int64 = 256 << 20
)

// DBError is a store call's failure, by the code claude.ai's runtime gives
// a page (invalid_argument, resource_exhausted, quota_exceeded,
// unavailable).
type DBError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *DBError) Error() string { return e.Code + ": " + e.Message }

func invalid(f string, a ...any) error {
	return &DBError{Code: "invalid_argument", Message: fmt.Sprintf(f, a...)}
}

func quota(f string, a ...any) error {
	return &DBError{Code: "quota_exceeded", Message: fmt.Sprintf(f, a...)}
}

// checkSegment says why s can't be a path segment, or nil.
func checkSegment(s string) error {
	if s == "" {
		return errors.New("a path has no empty segment")
	}
	if s == "." || s == ".." {
		return fmt.Errorf("%q can't be a segment", s)
	}
	if len(s) > maxSegBytes {
		return fmt.Errorf("a segment is at most %d bytes", maxSegBytes)
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_-.~:@+", c)) {
			return fmt.Errorf("segment %q: segments use letters, digits and _ - . ~ : @ + only", s)
		}
	}
	return nil
}

// CheckPath is a store path's segments; doc says whether it names a
// document (an even number of segments) or a collection (odd).
func CheckPath(p string, doc bool) ([]string, error) {
	if len(p) > maxPathBytes {
		return nil, invalid("a path is at most %d bytes", maxPathBytes)
	}
	segs := strings.Split(p, "/")
	if p == "" {
		segs = nil
	}
	if len(segs) == 0 || len(segs) > maxSegments {
		return nil, invalid("a path has 1 to %d segments; %q has %d", maxSegments, p, len(segs))
	}
	for _, s := range segs {
		if err := checkSegment(s); err != nil {
			return nil, invalid("%v", err)
		}
	}
	switch {
	case doc && len(segs)%2 != 0:
		return nil, invalid("%q has %d segments, so it is a collection: a document's path has an even number", p, len(segs))
	case !doc && len(segs)%2 == 0:
		return nil, invalid("%q has %d segments, so it is a document: a collection's path has an odd number", p, len(segs))
	}
	return segs, nil
}

// Doc is one document as the store gives it.
type Doc struct {
	Path    string         `json:"path"`
	ID      string         `json:"id"`
	Data    map[string]any `json:"data"`
	Version int64          `json:"version"`
	Updated time.Time      `json:"updated"`
}

// Filter is one where() of a query.
type Filter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

// Query is a read of one collection.
type Query struct {
	Collection string   `json:"collection"`
	Where      []Filter `json:"where,omitempty"`
	OrderBy    string   `json:"orderBy,omitempty"`
	Desc       bool     `json:"desc,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	Cursor     string   `json:"cursor,omitempty"`
	StartAfter string   `json:"startAfter,omitempty"`
}

// ReadCheck asserts the version/existence of a document read during an
// optimistic transaction (CommitTx).
type ReadCheck struct {
	Path    string `json:"path"`
	Exists  bool   `json:"exists"`
	Version int64  `json:"version"`
}

// DB is one artifact's store, as one viewer reaches it.
type DB struct {
	id    string
	rules *ruleSet
	who   Viewer
}

// OpenDB is artifact id's store as viewer who reaches it from version n
// (0: the newest), under the rules the db declaration in force there
// sets (DBRules). It needs no db declaration: an agent reads and seeds
// the store of a page that declares one later.
func OpenDB(id string, n int, who Viewer) (*DB, error) {
	a, err := readMeta(id)
	if err != nil {
		return nil, err
	}
	if a.Version(n) == nil {
		return nil, ErrNotFound
	}
	return &DB{id: id, rules: compileRules(DBRules(a, n)), who: who}, nil
}

// DBRules is the db declaration in force for artifact a's version n (0:
// the newest): that version's, or the newest's when it declares none.
func DBRules(a *Artifact, n int) *DBConfig {
	for _, v := range []*Version{a.Version(n), a.Latest()} {
		if v == nil || !v.Capabilities.Has("db") {
			continue
		}
		c, err := ParseDBConfig(v.Capabilities["db"])
		if err == nil {
			return c
		}
	}
	return nil
}

var (
	handlesMu sync.Mutex
	handles   = map[string]*dbHandle{}
)

// dbHandle is an open data.db, and the file it was when it was opened: the
// page's folder can be moved or deleted by another magpie, and the next page
// at the id has its own (MovePage).
type dbHandle struct {
	*sql.DB
	file os.FileInfo
}

// handle is the artifact's open data.db; create makes it when there is none.
func handle(id string, create bool) (*sql.DB, error) {
	handlesMu.Lock()
	defer handlesMu.Unlock()
	if h := handles[id]; h != nil {
		if fi, err := os.Stat(filepath.Join(folder(id), dataName)); err == nil && os.SameFile(fi, h.file) {
			return h.DB, nil
		}
		h.Close()
		delete(handles, id)
		delete(docFieldIdx, id)
	}
	// a store is never made, or opened again, for an artifact gone
	if _, err := os.Stat(filepath.Join(folder(id), metaName)); err != nil {
		if create {
			return nil, ErrNotFound
		}
		return nil, nil
	}
	p := filepath.Join(folder(id), dataName)
	if !create {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
	}
	slashed := filepath.ToSlash(p)
	if len(slashed) >= 2 && slashed[1] == ':' {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed, RawQuery: "_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"}
	sqlitedb.KeepPrivate(p)
	h, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	h.SetMaxOpenConns(1)
	if _, err := h.Exec(`CREATE TABLE IF NOT EXISTS docs (
		path TEXT PRIMARY KEY,
		coll TEXT NOT NULL,
		body TEXT NOT NULL,
		version INTEGER NOT NULL,
		updated INTEGER NOT NULL,
		lease_holder TEXT NOT NULL DEFAULT '',
		lease_until INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX IF NOT EXISTS docs_coll ON docs(coll);
	CREATE INDEX IF NOT EXISTS docs_coll_path ON docs(coll, path);
	CREATE TABLE IF NOT EXISTS totals (k INTEGER PRIMARY KEY CHECK (k = 0), docs INTEGER NOT NULL, bytes INTEGER NOT NULL);
	INSERT OR IGNORE INTO totals VALUES (0, 0, 0);`); err != nil {
		h.Close()
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		h.Close()
		return nil, err
	}
	handles[id] = &dbHandle{h, fi}
	return h, nil
}

// closeDB lets go of the artifact's data.db, before its folder goes.
func closeDB(id string) {
	handlesMu.Lock()
	defer handlesMu.Unlock()
	if h := handles[id]; h != nil {
		h.Close()
		delete(handles, id)
	}
	delete(docFieldIdx, id)
}

// CloseDBs lets go of every open data.db. Windows can't remove a folder
// while a file in it is open, so a test's folder needs this first.
func CloseDBs() {
	handlesMu.Lock()
	defer handlesMu.Unlock()
	for id, h := range handles {
		h.Close()
		delete(handles, id)
	}
	clear(docFieldIdx)
}

// dbTotals returns the number of documents and total JSON byte size stored in
// artifact id's data.db, or (0, 0, nil) when it has no database yet.
func dbTotals(id string) (docs, bytes int64, err error) {
	h, err := handle(id, false)
	if err != nil || h == nil {
		return 0, 0, err
	}
	if err := h.QueryRow(`SELECT docs, bytes FROM totals WHERE k = 0`).Scan(&docs, &bytes); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	return docs, bytes, nil
}

// ClearData deletes all documents stored in artifact id's data.db, and what
// its `server` keeps, and notifies any live subscribers. The documents are deleted in the database, not with
// its file: another magpie (the gateway, when the CLI clears) may have it
// open, and would go on serving, and writing, a file no longer there.
func ClearData(id string) error {
	defer lock()()
	if _, err := readMeta(id); err != nil {
		return err
	}
	if err := clearServerUnlocked(id); err != nil {
		return err
	}
	h, err := handle(id, false)
	if err == nil && h != nil {
		err = emptyDB(h)
	}
	if err != nil {
		if !damaged(err) {
			return unavailable(err)
		}
		// no database SQLite can read, so nobody is served from it
		closeDB(id)
		for _, name := range []string{dataName, dataName + "-wal", dataName + "-shm"} {
			if err := os.Remove(filepath.Join(folder(id), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	notify(id)
	return nil
}

// emptyDB deletes every document in h, and what the file still holds of them.
func emptyDB(h *sql.DB) error {
	// the pragma and what follows it are one connection's: h has only one
	if _, err := h.Exec(`PRAGMA secure_delete = ON`); err != nil {
		return err
	}
	defer h.Exec(`PRAGMA secure_delete = OFF`)
	tx, err := h.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM docs`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE totals SET docs = 0, bytes = 0`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// the space, and the log's copy of what was written: a reader in another
	// process can hold these back, and then its next checkpoint does it
	h.Exec(`VACUUM`)
	h.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}

// damaged is whether err says the file is no database, or a broken one.
func damaged(err error) bool {
	var e interface{ Code() int }
	if !errors.As(err, &e) {
		return false
	}
	switch e.Code() & 0xff {
	case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
		return true
	}
	return false
}

func unavailable(err error) error {
	return &DBError{Code: "unavailable", Message: err.Error()}
}

func readDoc(path string, body string, version, updated int64) (*Doc, error) {
	d := &Doc{Path: path, ID: path[strings.LastIndex(path, "/")+1:], Version: version, Updated: time.UnixMilli(updated).UTC()}
	if err := json.Unmarshal([]byte(body), &d.Data); err != nil {
		return nil, fmt.Errorf("%s doesn't read: %w", path, err)
	}
	return d, nil
}

// Get is the document at p, nil when there is none or the viewer can't
// see it: the two are the same to the viewer.
func (db *DB) Get(p string) (*Doc, error) {
	segs, err := CheckPath(p, true)
	if err != nil {
		return nil, err
	}
	if !db.rules.can(db.who, segs, false) {
		return nil, nil
	}
	h, err := handle(db.id, false)
	if err != nil || h == nil {
		return nil, err
	}
	var body string
	var version, updated int64
	err = h.QueryRow(`SELECT body, version, updated FROM docs WHERE path = ?`, p).Scan(&body, &version, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}
	return readDoc(p, body, version, updated)
}

// RunPage returns one page of documents matching q, with next set to an
// opaque cursor when more matching documents follow.
func (db *DB) RunPage(q Query) ([]*Doc, string, error) {
	offset := 0
	if q.Cursor != "" {
		raw, ok := strings.CutPrefix(q.Cursor, "o:")
		if !ok {
			return nil, "", invalid("invalid cursor %q", q.Cursor)
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, "", invalid("invalid cursor %q", q.Cursor)
		}
		offset = n
	}
	limit := q.Limit
	if limit == 0 && offset > 0 {
		limit = 100
	}
	inner := q
	inner.Cursor = ""
	if limit > 0 {
		// fetch up to offset+limit+1 so we know if another page exists
		need := offset + limit + 1
		if need > maxLimit {
			inner.Limit = 0 // let full scan handle offsets beyond maxLimit cleanly
		} else {
			inner.Limit = need
		}
	}
	all, err := db.Run(inner)
	if err != nil {
		return nil, "", err
	}
	if offset >= len(all) {
		return []*Doc{}, "", nil
	}
	all = all[offset:]
	if limit > 0 && len(all) > limit {
		return all[:limit], fmt.Sprintf("o:%d", offset+limit), nil
	}
	return all, "", nil
}

// Run is the documents q matches that the viewer can see, in its order.
func (db *DB) Run(q Query) ([]*Doc, error) {
	segs, err := CheckPath(q.Collection, false)
	if err != nil {
		return nil, err
	}
	if len(q.Where) > maxFilters {
		return nil, invalid("a query has at most %d filters", maxFilters)
	}
	for _, f := range q.Where {
		if err := checkFilter(f); err != nil {
			return nil, err
		}
	}
	if q.Limit < 0 || q.Limit > maxLimit {
		return nil, invalid("a limit is 1 to %d", maxLimit)
	}
	h, err := handle(db.id, false)
	if err != nil {
		return nil, err
	}
	if h == nil {
		return []*Doc{}, nil
	}
	whereSQL, whereArgs, eqField := buildWhereSQL(q.Where)
	if eqField != "" {
		maybeIndexField(db.id, h, eqField, false)
	}

	// Fast indexed ORDER BY + LIMIT path when OrderBy is a plain JSON field:
	// scans present values via SQLite (forward for ASC, backward for DESC),
	// stops once Limit matches are collected past any tie bucket, and only
	// reads missing-field rows if fewer than Limit matched.
	if q.OrderBy != "" && q.Limit > 0 && q.StartAfter == "" {
		if jp, ok := jsonFieldLiteral(q.OrderBy); ok {
			maybeIndexField(db.id, h, q.OrderBy, true)
			out, ok, err := db.runOrderedLimit(h, segs, q, jp, whereSQL, whereArgs)
			if err != nil {
				return nil, err
			}
			if ok {
				return out, nil
			}
		}
	}

	args := make([]any, 0, 1+len(whereArgs))
	args = append(args, q.Collection)
	args = append(args, whereArgs...)
	rows, err := h.Query(`SELECT path, body, version, updated FROM docs WHERE coll = ?`+whereSQL+` ORDER BY path`, args...)
	if err != nil {
		return nil, unavailable(err)
	}
	defer rows.Close()
	out := []*Doc{}
	for rows.Next() {
		var p, body string
		var version, updated int64
		if err := rows.Scan(&p, &body, &version, &updated); err != nil {
			return nil, unavailable(err)
		}
		if !db.rules.can(db.who, append(segs[:len(segs):len(segs)], p[strings.LastIndex(p, "/")+1:]), false) {
			continue
		}
		d, err := readDoc(p, body, version, updated)
		if err != nil {
			continue
		}
		if matches(d.Data, q.Where) {
			out = append(out, d)
			if q.OrderBy == "" && q.StartAfter == "" && q.Limit > 0 && len(out) >= q.Limit {
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, unavailable(err)
	}
	if q.OrderBy != "" {
		sortDocs(out, q.OrderBy, q.Desc)
	}
	if q.StartAfter != "" {
		cut := -1
		for i, d := range out {
			if d.ID == q.StartAfter {
				cut = i
				break
			}
		}
		if cut < 0 {
			return []*Doc{}, nil
		}
		out = out[cut+1:]
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// Count returns the number of documents in q.Collection matching q.Where that
// this viewer is permitted to read.
func (db *DB) Count(q Query) (int, error) {
	docs, err := db.Run(Query{Collection: q.Collection, Where: q.Where})
	if err != nil {
		return 0, err
	}
	return len(docs), nil
}

func sortDocs(out []*Doc, field string, desc bool) {
	sort.SliceStable(out, func(i, j int) bool {
		a, aok := out[i].Data[field]
		b, bok := out[j].Data[field]
		switch {
		case !aok || !bok:
			// a document missing the field sorts last, either way
			return aok && !bok
		case desc:
			return compare(b, a) < 0
		}
		return compare(a, b) < 0
	})
}

const (
	autoIndexMinDocs = 256
	autoIndexMaxPer  = 12
)

// docFieldIdx is, per open store, the names of its field indexes (on disk
// or being built), read from sqlite_master on first use.
var docFieldIdx = map[string]map[string]bool{}

// jsonFieldLiteral returns a SQLite single-quoted JSON1 path literal '$."f"'
// for printable ASCII field names without quotes or backslashes.
func jsonFieldLiteral(field string) (string, bool) {
	if field == "" || len(field) > 128 {
		return "", false
	}
	for i := range len(field) {
		c := field[i]
		if c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || c == '\'' {
			return "", false
		}
	}
	return `'$."` + field + `"'`, true
}

func orderKindExpr(jp string) string {
	return `CASE json_type(body, ` + jp + `) WHEN 'null' THEN 0 WHEN 'false' THEN 1 WHEN 'true' THEN 1 WHEN 'integer' THEN 2 WHEN 'real' THEN 2 WHEN 'text' THEN 3 WHEN 'array' THEN 4 ELSE 5 END`
}

func orderValExpr(jp string) string {
	return `CASE json_type(body, ` + jp + `) WHEN 'false' THEN 0 WHEN 'true' THEN 1 WHEN 'integer' THEN CAST(json_extract(body, ` + jp + `) AS REAL) WHEN 'real' THEN CAST(json_extract(body, ` + jp + `) AS REAL) WHEN 'text' THEN json_extract(body, ` + jp + `) END`
}

// maybeIndexField builds an expression index on field once a store is big
// enough to gain from one. A page's script picks the fields, so the count
// is held on what is on disk: the slot is taken under the lock before the
// index is built (parallel queries can't each pass the check), and the
// count is read from sqlite_master when the store is first touched (a
// restart doesn't give out another autoIndexMaxPer). Each index is
// partial, over the docs that have the field, so its bytes stay within
// what the store's quota already counts; an older index that held every
// doc, or one past the cap, is dropped.
func maybeIndexField(id string, h *sql.DB, field string, ordered bool) {
	jp, ok := jsonFieldLiteral(field)
	if !ok {
		return
	}
	var totalDocs int64
	if err := h.QueryRow(`SELECT docs FROM totals WHERE k = 0`).Scan(&totalDocs); err != nil || totalDocs < autoIndexMinDocs {
		return
	}
	tag := "eqp:" + field
	if ordered {
		tag = "ord:" + field
	}
	sum := sha256.Sum256([]byte(tag))
	name := "docs_jf_" + hex.EncodeToString(sum[:8])

	handlesMu.Lock()
	seen, known := docFieldIdx[id]
	handlesMu.Unlock()
	if !known {
		onDisk, err := fieldIndexesOnDisk(h)
		if err != nil {
			return // unknown: build nothing
		}
		handlesMu.Lock()
		if seen, known = docFieldIdx[id]; !known {
			seen = onDisk
			docFieldIdx[id] = seen
		}
		handlesMu.Unlock()
	}
	handlesMu.Lock()
	if seen[name] || len(seen) >= autoIndexMaxPer {
		handlesMu.Unlock()
		return
	}
	seen[name] = true // held even when the build fails: no retry storm
	handlesMu.Unlock()

	var ddl string
	if ordered {
		ddl = `CREATE INDEX IF NOT EXISTS ` + name + ` ON docs(coll, ` + orderKindExpr(jp) + `, ` + orderValExpr(jp) + `) WHERE json_type(body, ` + jp + `) IS NOT NULL`
	} else {
		ddl = `CREATE INDEX IF NOT EXISTS ` + name + ` ON docs(coll, json_type(body, ` + jp + `), json_extract(body, ` + jp + `), path) WHERE json_type(body, ` + jp + `) IS NOT NULL`
	}
	_, _ = h.Exec(ddl)
}

// fieldIndexesOnDisk is the store's field indexes, by name, after dropping
// any that hold every doc (built before they were partial) and any past
// autoIndexMaxPer.
func fieldIndexesOnDisk(h *sql.DB) (map[string]bool, error) {
	rows, err := h.Query(`SELECT name, coalesce(sql, '') FROM sqlite_master WHERE type = 'index' AND name LIKE 'docs\_jf\_%' ESCAPE '\' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var drop []string
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			rows.Close()
			return nil, err
		}
		if !fieldIndexName(name) {
			continue
		}
		if !strings.Contains(ddl, " WHERE ") || len(seen) >= autoIndexMaxPer {
			drop = append(drop, name)
			continue
		}
		seen[name] = true
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, name := range drop {
		_, _ = h.Exec(`DROP INDEX IF EXISTS ` + name)
	}
	return seen, nil
}

// fieldIndexName is a name maybeIndexField makes: docs_jf_ and 16 hex digits.
func fieldIndexName(name string) bool {
	hexPart, ok := strings.CutPrefix(name, "docs_jf_")
	if !ok || len(hexPart) != 16 {
		return false
	}
	_, err := hex.DecodeString(hexPart)
	return err == nil
}

func finiteNum(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

// buildWhereSQL builds a conservative SQLite superset prefilter for where.
// Every surviving row is still checked with Go's exact matches().
func buildWhereSQL(where []Filter) (string, []any, string) {
	if len(where) == 0 {
		return "", nil, ""
	}
	var b strings.Builder
	var args []any
	var eqField string
	for _, f := range where {
		jp, ok := jsonFieldLiteral(f.Field)
		if !ok {
			continue
		}
		jtype := `json_type(body, ` + jp + `)`
		jext := `json_extract(body, ` + jp + `)`
		switch f.Op {
		case "==":
			switch v := f.Value.(type) {
			case nil:
				b.WriteString(` AND ` + jtype + ` = 'null'`)
				if eqField == "" {
					eqField = f.Field
				}
			case bool:
				if v {
					b.WriteString(` AND ` + jtype + ` = 'true'`)
				} else {
					b.WriteString(` AND ` + jtype + ` = 'false'`)
				}
				if eqField == "" {
					eqField = f.Field
				}
			case string:
				b.WriteString(` AND ` + jtype + ` = 'text' AND ` + jext + ` = ?`)
				args = append(args, v)
				if eqField == "" {
					eqField = f.Field
				}
			case []any:
				b.WriteString(` AND ` + jtype + ` = 'array'`)
			case map[string]any:
				b.WriteString(` AND ` + jtype + ` = 'object'`)
			default:
				if n, ok := finiteNum(f.Value); ok {
					b.WriteString(` AND ` + jtype + ` IN ('integer','real') AND CAST(` + jext + ` AS REAL) = ?`)
					args = append(args, n)
				}
			}
		case "!=":
			b.WriteString(` AND ` + jtype + ` IS NOT NULL`)
			switch v := f.Value.(type) {
			case nil:
				b.WriteString(` AND ` + jtype + ` != 'null'`)
			case bool:
				if v {
					b.WriteString(` AND ` + jtype + ` != 'true'`)
				} else {
					b.WriteString(` AND ` + jtype + ` != 'false'`)
				}
			case string:
				b.WriteString(` AND (` + jtype + ` != 'text' OR ` + jext + ` != ?)`)
				args = append(args, v)
			default:
				if n, ok := finiteNum(f.Value); ok {
					b.WriteString(` AND (` + jtype + ` NOT IN ('integer','real') OR CAST(` + jext + ` AS REAL) != ?)`)
					args = append(args, n)
				}
			}
		case "<", "<=", ">", ">=":
			switch v := f.Value.(type) {
			case nil:
				if f.Op == "<" || f.Op == ">" {
					b.WriteString(` AND 0`)
				} else {
					b.WriteString(` AND ` + jtype + ` = 'null'`)
				}
			case bool:
				b.WriteString(` AND ` + jtype + ` IN ('false','true')`)
			case string:
				b.WriteString(` AND ` + jtype + ` = 'text' AND ` + jext + ` ` + f.Op + ` ?`)
				args = append(args, v)
				if eqField == "" {
					eqField = f.Field
				}
			default:
				if n, ok := finiteNum(f.Value); ok {
					b.WriteString(` AND ` + jtype + ` IN ('integer','real') AND CAST(` + jext + ` AS REAL) ` + f.Op + ` ?`)
					args = append(args, n)
				}
			}
		case "in":
			arr := f.Value.([]any)
			if len(arr) == 0 {
				b.WriteString(` AND 0`)
				continue
			}
			allStr := true
			for _, x := range arr {
				if _, ok := x.(string); !ok {
					allStr = false
					break
				}
			}
			if allStr {
				b.WriteString(` AND ` + jtype + ` = 'text' AND ` + jext + ` IN (?` + strings.Repeat(",?", len(arr)-1) + `)`)
				for _, x := range arr {
					args = append(args, x.(string))
				}
				if eqField == "" {
					eqField = f.Field
				}
			} else {
				b.WriteString(` AND ` + jtype + ` IS NOT NULL`)
			}
		case "not-in":
			b.WriteString(` AND ` + jtype + ` IS NOT NULL`)
			arr := f.Value.([]any)
			if len(arr) > 0 {
				allStr := true
				for _, x := range arr {
					if _, ok := x.(string); !ok {
						allStr = false
						break
					}
				}
				if allStr {
					b.WriteString(` AND (` + jtype + ` != 'text' OR ` + jext + ` NOT IN (?` + strings.Repeat(",?", len(arr)-1) + `))`)
					for _, x := range arr {
						args = append(args, x.(string))
					}
				}
			}
		case "array-contains":
			b.WriteString(` AND ` + jtype + ` = 'array'`)
			switch v := f.Value.(type) {
			case nil:
				b.WriteString(` AND EXISTS (SELECT 1 FROM json_each(body, ` + jp + `) WHERE type = 'null')`)
			case bool:
				if v {
					b.WriteString(` AND EXISTS (SELECT 1 FROM json_each(body, ` + jp + `) WHERE type = 'true')`)
				} else {
					b.WriteString(` AND EXISTS (SELECT 1 FROM json_each(body, ` + jp + `) WHERE type = 'false')`)
				}
			case string:
				b.WriteString(` AND EXISTS (SELECT 1 FROM json_each(body, ` + jp + `) WHERE type = 'text' AND value = ?)`)
				args = append(args, v)
			default:
				if n, ok := finiteNum(f.Value); ok {
					b.WriteString(` AND EXISTS (SELECT 1 FROM json_each(body, ` + jp + `) WHERE type IN ('integer','real') AND CAST(value AS REAL) = ?)`)
					args = append(args, n)
				}
			}
		}
	}
	return b.String(), args, eqField
}

func sameOrderKey(ka int, va any, kb int, vb any) bool {
	if ka != kb {
		return false
	}
	switch ka {
	case 0, 4, 5:
		return true // same bucket; arrays/objects sorted by Go compare
	case 1, 2:
		return num(va) == num(vb)
	case 3:
		sa, _ := va.(string)
		sb, _ := vb.(string)
		return sa == sb
	}
	return false
}

func (db *DB) runOrderedLimit(h *sql.DB, segs []string, q Query, jp, whereSQL string, whereArgs []any) ([]*Doc, bool, error) {
	dir := "ASC"
	if q.Desc {
		dir = "DESC"
	}
	kExpr := orderKindExpr(jp)
	vExpr := orderValExpr(jp)
	args := make([]any, 0, 1+len(whereArgs))
	args = append(args, q.Collection)
	args = append(args, whereArgs...)
	sqlStr := `SELECT path, body, version, updated, ` + kExpr + `, ` + vExpr +
		` FROM docs WHERE coll = ? AND json_type(body, ` + jp + `) IS NOT NULL` + whereSQL +
		` ORDER BY ` + kExpr + ` ` + dir + `, ` + vExpr + ` ` + dir
	rows, err := h.Query(sqlStr, args...)
	if err != nil {
		return nil, false, nil
	}
	defer rows.Close()
	out := make([]*Doc, 0, q.Limit)
	var cutKind int
	var cutVal any
	haveCut := false
	for rows.Next() {
		var p, body string
		var version, updated int64
		var rk int
		var rv any
		if err := rows.Scan(&p, &body, &version, &updated, &rk, &rv); err != nil {
			return nil, false, unavailable(err)
		}
		// Keep reading the tie bucket at the Limit boundary so path ASC
		// tie-breaking and array/object ordering match sort.SliceStable.
		if haveCut && !sameOrderKey(rk, rv, cutKind, cutVal) {
			break
		}
		if !db.rules.can(db.who, append(segs[:len(segs):len(segs)], p[strings.LastIndex(p, "/")+1:]), false) {
			continue
		}
		d, err := readDoc(p, body, version, updated)
		if err != nil {
			continue
		}
		if matches(d.Data, q.Where) {
			out = append(out, d)
			if !haveCut && len(out) >= q.Limit {
				cutKind, cutVal, haveCut = rk, rv, true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, unavailable(err)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Data[q.OrderBy], out[j].Data[q.OrderBy]
		var c int
		if q.Desc {
			c = compare(b, a)
		} else {
			c = compare(a, b)
		}
		if c != 0 {
			return c < 0
		}
		return out[i].Path < out[j].Path
	})
	if len(out) >= q.Limit {
		return out[:q.Limit], true, nil
	}
	// Fewer than Limit documents had the ordered field: append documents
	// missing the field in path ASC order.
	mRows, err := h.Query(`SELECT path, body, version, updated FROM docs WHERE coll = ? AND json_type(body, `+jp+`) IS NULL`+whereSQL+` ORDER BY path`, args...)
	if err != nil {
		return nil, false, unavailable(err)
	}
	defer mRows.Close()
	for mRows.Next() {
		var p, body string
		var version, updated int64
		if err := mRows.Scan(&p, &body, &version, &updated); err != nil {
			return nil, false, unavailable(err)
		}
		if !db.rules.can(db.who, append(segs[:len(segs):len(segs)], p[strings.LastIndex(p, "/")+1:]), false) {
			continue
		}
		d, err := readDoc(p, body, version, updated)
		if err != nil {
			continue
		}
		if matches(d.Data, q.Where) {
			out = append(out, d)
			if len(out) >= q.Limit {
				break
			}
		}
	}
	if err := mRows.Err(); err != nil {
		return nil, false, unavailable(err)
	}
	return out, true, nil
}

var filterOps = []string{"==", "!=", "<", "<=", ">", ">=", "in", "not-in", "array-contains"}

func checkFilter(f Filter) error {
	if f.Field == "" {
		return invalid("a filter names a field")
	}
	ok := false
	for _, o := range filterOps {
		ok = ok || f.Op == o
	}
	if !ok {
		return invalid("%q isn't an operator; they are %s", f.Op, strings.Join(filterOps, " "))
	}
	if f.Op == "in" || f.Op == "not-in" {
		arr, isArr := f.Value.([]any)
		if !isArr || len(arr) > maxInValues {
			return invalid("%s takes an array of at most %d values", f.Op, maxInValues)
		}
	}
	return nil
}

func matches(data map[string]any, where []Filter) bool {
	for _, f := range where {
		v, has := data[f.Field]
		switch f.Op {
		case "==":
			if !has || compare(v, f.Value) != 0 {
				return false
			}
		case "!=":
			if !has || compare(v, f.Value) == 0 {
				return false
			}
		case "<", "<=", ">", ">=":
			if !has || kind(v) != kind(f.Value) {
				return false
			}
			c := compare(v, f.Value)
			if f.Op == "<" && c >= 0 || f.Op == "<=" && c > 0 || f.Op == ">" && c <= 0 || f.Op == ">=" && c < 0 {
				return false
			}
		case "in", "not-in":
			in := false
			for _, x := range f.Value.([]any) {
				in = in || has && compare(v, x) == 0
			}
			if !has || in != (f.Op == "in") {
				return false
			}
		case "array-contains":
			arr, ok := v.([]any)
			if !ok {
				return false
			}
			in := false
			for _, x := range arr {
				in = in || compare(x, f.Value) == 0
			}
			if !in {
				return false
			}
		}
	}
	return true
}

// kind orders JSON values as Firestore does: null, booleans, numbers,
// strings, arrays, objects.
func kind(v any) int {
	switch v.(type) {
	case nil:
		return 0
	case bool:
		return 1
	case float64, json.Number, int, int64:
		return 2
	case string:
		return 3
	case []any:
		return 4
	}
	return 5
}

func num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return math.NaN()
}

// compare orders two JSON values: by kind, then by value.
func compare(a, b any) int {
	ka, kb := kind(a), kind(b)
	if ka != kb {
		return ka - kb
	}
	switch ka {
	case 1:
		x, y := a.(bool), b.(bool)
		if x == y {
			return 0
		}
		if !x {
			return -1
		}
		return 1
	case 2:
		x, y := num(a), num(b)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	case 3:
		return strings.Compare(a.(string), b.(string))
	case 4:
		x, y := a.([]any), b.([]any)
		for i := 0; i < len(x) && i < len(y); i++ {
			if c := compare(x[i], y[i]); c != 0 {
				return c
			}
		}
		return len(x) - len(y)
	case 5:
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return bytes.Compare(x, y)
	}
	return 0
}

// checkBody says why data can't be a document's body.
func checkBody(data map[string]any) ([]byte, error) {
	if data == nil {
		return nil, invalid("a document's body is a JSON object")
	}
	if depth(data) > maxDocDepth {
		return nil, invalid("a document is at most %d levels deep", maxDocDepth)
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, invalid("the body isn't plain JSON: %v", err)
	}
	if len(b) > maxDocBytes {
		return nil, invalid("the document is %d bytes; the most is %d (256 KiB)", len(b), maxDocBytes)
	}
	if !utf8.Valid(b) {
		return nil, invalid("the body isn't UTF-8")
	}
	return b, nil
}

func depth(v any) int {
	switch x := v.(type) {
	case map[string]any:
		d := 0
		for _, e := range x {
			d = max(d, depth(e))
		}
		return d + 1
	case []any:
		d := 0
		for _, e := range x {
			d = max(d, depth(e))
		}
		return d + 1
	}
	return 0
}

// isDeleteSentinel reports whether v is {"__delete__": true}.
func isDeleteSentinel(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return false
	}
	b, ok := m["__delete__"].(bool)
	return ok && b
}

// hasDeleteSentinel reports whether v contains {"__delete__": true} anywhere.
func hasDeleteSentinel(v any) bool {
	if isDeleteSentinel(v) {
		return true
	}
	switch x := v.(type) {
	case map[string]any:
		for _, val := range x {
			if hasDeleteSentinel(val) {
				return true
			}
		}
	case []any:
		for _, val := range x {
			if hasDeleteSentinel(val) {
				return true
			}
		}
	}
	return false
}

// merge puts patch into base, nested objects recursively; anything else,
// arrays included, replaces the field.
func merge(base, patch map[string]any) map[string]any {
	out, _ := mergeDelete(base, patch)
	return out
}

func jsonValueKey(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func isFieldOpSentinel(v any) (string, map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", nil, false
	}
	op, ok := m["__magpie_op__"].(string)
	if !ok || op == "" {
		return "", nil, false
	}
	return op, m, true
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

// applyFieldOps resolves FieldValue sentinels (increment, arrayUnion,
// arrayRemove, serverTimestamp, delete) and legacy {"__delete__": true}
// against base, returning the resulting document map.
func applyFieldOps(base, patch map[string]any, nowMs int64, isSet bool) (map[string]any, error) {
	out := make(map[string]any, len(base)+len(patch))
	if !isSet {
		for k, v := range base {
			out[k] = v
		}
	}
	for k, v := range patch {
		if isDeleteSentinel(v) {
			if isSet {
				return nil, invalid(`{"__delete__": true} is for update, not set`)
			}
			delete(out, k)
			continue
		}
		if op, m, ok := isFieldOpSentinel(v); ok {
			switch op {
			case "delete":
				delete(out, k)
			case "serverTimestamp":
				out[k] = time.UnixMilli(nowMs).UTC().Format(time.RFC3339Nano)
			case "increment":
				delta, ok := toFloat64(m["by"])
				if !ok {
					return nil, invalid("FieldValue.increment requires a finite number (field %q)", k)
				}
				cur := 0.0
				if !isSet {
					if f, ok := toFloat64(out[k]); ok {
						cur = f
					}
				}
				sum := cur + delta
				if math.IsNaN(sum) || math.IsInf(sum, 0) {
					return nil, invalid("FieldValue.increment overflow on field %q", k)
				}
				out[k] = sum
			case "arrayUnion":
				elems, ok := m["elements"].([]any)
				if !ok {
					return nil, invalid("FieldValue.arrayUnion requires an elements array (field %q)", k)
				}
				var cur []any
				if !isSet {
					if existing, ok := out[k].([]any); ok {
						cur = append(cur, existing...)
					}
				}
				seen := make(map[string]bool, len(cur))
				for _, item := range cur {
					seen[jsonValueKey(item)] = true
				}
				for _, item := range elems {
					jk := jsonValueKey(item)
					if !seen[jk] {
						seen[jk] = true
						cur = append(cur, item)
					}
				}
				if cur == nil {
					cur = []any{}
				}
				out[k] = cur
			case "arrayRemove":
				elems, ok := m["elements"].([]any)
				if !ok {
					return nil, invalid("FieldValue.arrayRemove requires an elements array (field %q)", k)
				}
				drop := make(map[string]bool, len(elems))
				for _, item := range elems {
					drop[jsonValueKey(item)] = true
				}
				next := []any{}
				if !isSet {
					if existing, ok := out[k].([]any); ok {
						for _, item := range existing {
							if !drop[jsonValueKey(item)] {
								next = append(next, item)
							}
						}
					}
				}
				out[k] = next
			default:
				return nil, invalid("unknown field operator %q on field %q", op, k)
			}
			continue
		}
		if pm, pok := v.(map[string]any); pok {
			var bm map[string]any
			if !isSet {
				bm, _ = out[k].(map[string]any)
			}
			if bm == nil {
				bm = map[string]any{}
			}
			merged, err := applyFieldOps(bm, pm, nowMs, isSet)
			if err != nil {
				return nil, err
			}
			out[k] = merged
			continue
		}
		if arr, ok := v.([]any); ok && hasDeleteSentinel(arr) {
			return nil, invalid(`{"__delete__": true} cannot be used inside arrays (field %q)`, k)
		}
		out[k] = v
	}
	return out, nil
}

// mergeDelete merges patch into base, deleting any key whose patch value is
// {"__delete__": true} at any object depth and rejecting the sentinel inside arrays.
func mergeDelete(base, patch map[string]any) (map[string]any, error) {
	return applyFieldOps(base, patch, time.Now().UnixMilli(), false)
}

// Change is a write the store made: the paths it touched.
type Change struct {
	Artifact string
	Paths    []string
	// Version, when set, is a new version published: no data changed
	Version int
	// Comments: the artifact's comments changed, and no data did
	Comments bool
	// Link: the artifact's shared link or its visitors' comments changed
	// (visitors.go), which are the viewer's alone to hear of
	Link bool
}

var (
	watchMu  sync.Mutex
	watchers = map[string]map[chan Change]bool{}
)

// Watch gives the store's writes to artifact id as they are made in this
// process; another process's (the CLI's) show in DataVersion.
func Watch(id string) (<-chan Change, func()) {
	ch := make(chan Change, 64)
	watchMu.Lock()
	if watchers[id] == nil {
		watchers[id] = map[chan Change]bool{}
	}
	watchers[id][ch] = true
	watchMu.Unlock()
	return ch, func() {
		watchMu.Lock()
		delete(watchers[id], ch)
		if len(watchers[id]) == 0 {
			delete(watchers, id)
		}
		watchMu.Unlock()
	}
}

func notify(id string, paths ...string) { tell(Change{Artifact: id, Paths: paths}) }

// notifyVersion tells id's watchers that version n is published.
func notifyVersion(id string, n int) { tell(Change{Artifact: id, Version: n}) }

func tell(c Change) {
	watchMu.Lock()
	defer watchMu.Unlock()
	for ch := range watchers[c.Artifact] {
		select {
		case ch <- c:
		default:
			// a watcher that fell behind reads everything again (and
			// the newest version, from the store)
			select {
			case ch <- Change{Artifact: c.Artifact}:
			default:
			}
		}
	}
}

// DataVersion changes when another connection, in this process or
// another, has written artifact id's store; 0 when it has none.
func DataVersion(id string) int64 {
	h, err := handle(id, false)
	if err != nil || h == nil {
		return 0
	}
	var n int64
	h.QueryRow(`PRAGMA data_version`).Scan(&n)
	return n
}

// Op is one write of a batch: set, update or delete.
type Op struct {
	Op        string         `json:"op"`
	Path      string         `json:"path"`
	Data      map[string]any `json:"data,omitempty"`
	IfVersion *int64         `json:"if_version,omitempty"`
}

// Set writes the whole document at p, making it if there is none.
func (db *DB) Set(p string, data map[string]any) error {
	return db.Batch([]Op{{Op: "set", Path: p, Data: data}})
}

// Update merges data into the document at p, which must be there.
func (db *DB) Update(p string, data map[string]any) error {
	return db.Batch([]Op{{Op: "update", Path: p, Data: data}})
}

// Delete takes the document at p away; one not there is done. Documents
// nested below it stay.
func (db *DB) Delete(p string) error {
	return db.Batch([]Op{{Op: "delete", Path: p}})
}

// Batch makes the writes together, or none of them.
func (db *DB) Batch(ops []Op) error {
	return db.CommitTx(nil, ops)
}

// CommitTx atomically verifies every ReadCheck precondition and applies all
// ops inside a single SQLite transaction. Any read-version mismatch returns
// DBError{Code: "aborted"} with nothing written.
func (db *DB) CommitTx(reads []ReadCheck, ops []Op) error {
	if len(reads) > 500 {
		return invalid("a transaction has at most 500 read preconditions")
	}
	for _, rc := range reads {
		segs, err := CheckPath(rc.Path, true)
		if err != nil {
			return err
		}
		if !db.rules.can(db.who, segs, false) {
			return invalid("this viewer can't read %s", rc.Path)
		}
	}
	if len(ops) == 0 && len(reads) == 0 {
		return nil
	}
	if len(ops) > 500 {
		return invalid("a batch has at most 500 writes")
	}
	now := time.Now().UnixMilli()
	type prepared struct {
		op   Op
		body []byte
	}
	var ready []prepared
	for _, o := range ops {
		segs, err := CheckPath(o.Path, true)
		if err != nil {
			return err
		}
		if !db.rules.can(db.who, segs, true) {
			return invalid("this viewer can't write %s", o.Path)
		}
		if o.IfVersion != nil && *o.IfVersion < 0 {
			return invalid("if_version must be >= 0 (0 requires the document not to exist)")
		}
		p := prepared{op: o}
		switch o.Op {
		case "set":
			if o.Data == nil {
				return invalid("a document's body is a JSON object")
			}
			if hasDeleteSentinel(o.Data) {
				return invalid(`{"__delete__": true} is for update, not set`)
			}
			resolved, err := applyFieldOps(nil, o.Data, now, true)
			if err != nil {
				return err
			}
			if p.body, err = checkBody(resolved); err != nil {
				return err
			}
		case "update":
			if o.Data == nil {
				return invalid("an update's body is a JSON object")
			}
		case "delete":
		default:
			return invalid("%q isn't a write; they are set, update and delete", o.Op)
		}
		ready = append(ready, p)
	}
	if _, err := readMeta(db.id); err != nil {
		return err
	}
	h, err := handle(db.id, true)
	if err != nil {
		return unavailable(err)
	}
	tx, err := h.Begin()
	if err != nil {
		return unavailable(err)
	}
	defer tx.Rollback()
	// Check optimistic transaction read preconditions before any writes.
	if len(reads) > 0 {
		chkStmt, err := tx.Prepare(`SELECT version FROM docs WHERE path = ?`)
		if err != nil {
			return unavailable(err)
		}
		defer chkStmt.Close()
		for _, rc := range reads {
			var curVer int64
			err := chkStmt.QueryRow(rc.Path).Scan(&curVer)
			curExists := err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return unavailable(err)
			}
			if curExists != rc.Exists || (curExists && curVer != rc.Version) {
				return &DBError{Code: "aborted", Message: fmt.Sprintf("transaction conflict on %s", rc.Path)}
			}
		}
	}
	if len(ready) == 0 {
		return nil
	}
	// what the store holds, kept beside it so a write never reads every
	// document to know
	var docs, size int64
	if err := tx.QueryRow(`SELECT docs, bytes FROM totals`).Scan(&docs, &size); err != nil {
		return unavailable(err)
	}
	var (
		selMeta *sql.Stmt
		selBody *sql.Stmt
		delStmt *sql.Stmt
		upStmt  *sql.Stmt
	)
	defer func() {
		if selMeta != nil {
			selMeta.Close()
		}
		if selBody != nil {
			selBody.Close()
		}
		if delStmt != nil {
			delStmt.Close()
		}
		if upStmt != nil {
			upStmt.Close()
		}
	}()
	var paths []string
	for _, p := range ready {
		o := p.op
		coll := o.Path[:strings.LastIndex(o.Path, "/")]
		var oldBody string
		var oldLen int64
		var version int64
		var err error
		if o.Op == "update" {
			if selBody == nil {
				if selBody, err = tx.Prepare(`SELECT body, version FROM docs WHERE path = ?`); err != nil {
					return unavailable(err)
				}
			}
			err = selBody.QueryRow(o.Path).Scan(&oldBody, &version)
			oldLen = int64(len(oldBody))
		} else {
			if selMeta == nil {
				if selMeta, err = tx.Prepare(`SELECT octet_length(body), version FROM docs WHERE path = ?`); err != nil {
					return unavailable(err)
				}
			}
			err = selMeta.QueryRow(o.Path).Scan(&oldLen, &version)
		}
		exists := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return unavailable(err)
		}
		if o.IfVersion != nil {
			want := *o.IfVersion
			if want == 0 && exists {
				return &DBError{Code: "conflict", Message: fmt.Sprintf("%s already exists at version %d (if_version was 0)", o.Path, version)}
			}
			if want > 0 && (!exists || version != want) {
				cur := int64(0)
				if exists {
					cur = version
				}
				return &DBError{Code: "conflict", Message: fmt.Sprintf("%s is at version %d (if_version was %d)", o.Path, cur, want)}
			}
		}
		switch o.Op {
		case "delete":
			if !exists {
				continue
			}
			if delStmt == nil {
				if delStmt, err = tx.Prepare(`DELETE FROM docs WHERE path = ?`); err != nil {
					return unavailable(err)
				}
			}
			if _, err := delStmt.Exec(o.Path); err != nil {
				return unavailable(err)
			}
			docs, size = docs-1, size-oldLen
			paths = append(paths, o.Path)
			continue
		case "update":
			if !exists {
				return invalid("update needs %s to exist; set makes it", o.Path)
			}
			var base map[string]any
			if err := json.Unmarshal([]byte(oldBody), &base); err != nil {
				base = map[string]any{}
			}
			merged, err := applyFieldOps(base, o.Data, now, false)
			if err != nil {
				return err
			}
			if p.body, err = checkBody(merged); err != nil {
				return err
			}
		}
		if !exists && docs >= maxDocs {
			return quota("the artifact's database holds %d documents, the most it may", maxDocs)
		}
		grown := size - oldLen + int64(len(p.body))
		if grown > maxDataBytes && int64(len(p.body)) > oldLen {
			return quota("the artifact's database would hold over %d MiB, the most it may", maxDataBytes>>20)
		}
		if !exists {
			docs++
		}
		size = grown
		if upStmt == nil {
			if upStmt, err = tx.Prepare(`INSERT INTO docs(path, coll, body, version, updated) VALUES(?, ?, ?, ?, ?)
				ON CONFLICT(path) DO UPDATE SET body = excluded.body, version = excluded.version, updated = excluded.updated`); err != nil {
				return unavailable(err)
			}
		}
		if _, err := upStmt.Exec(o.Path, coll, string(p.body), version+1, now); err != nil {
			return unavailable(err)
		}
		paths = append(paths, o.Path)
	}
	if _, err := tx.Exec(`UPDATE totals SET docs = ?, bytes = ?`, docs, size); err != nil {
		return unavailable(err)
	}
	if err := tx.Commit(); err != nil {
		return unavailable(err)
	}
	if len(paths) > 0 {
		notify(db.id, paths...)
	}
	return nil
}

// Lease is an acquire's answer.
type Lease struct {
	Acquired  bool      `json:"acquired"`
	Version   int64     `json:"version,omitempty"`
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
	Holder    string    `json:"holder,omitempty"`
}

// Acquire takes a short lease on the document at p for holder, when no
// one else holds it, merging data into the document then.
func (db *DB) Acquire(p, holder string, ttl time.Duration, data map[string]any) (*Lease, error) {
	segs, err := CheckPath(p, true)
	if err != nil {
		return nil, err
	}
	if holder == "" || len(holder) > 200 {
		return nil, invalid("acquire names its holder, at most 200 bytes")
	}
	if !db.rules.can(db.who, segs, true) {
		return nil, invalid("this viewer can't write %s", p)
	}
	if ttl <= 0 {
		ttl = defaultLease
	}
	ttl = min(max(ttl, minLease), maxLease)
	if _, err := readMeta(db.id); err != nil {
		return nil, err
	}
	h, err := handle(db.id, true)
	if err != nil {
		return nil, unavailable(err)
	}
	tx, err := h.Begin()
	if err != nil {
		return nil, unavailable(err)
	}
	defer tx.Rollback()
	now := time.Now()
	var body, lh string
	var version, until int64
	err = tx.QueryRow(`SELECT body, version, lease_holder, lease_until FROM docs WHERE path = ?`, p).Scan(&body, &version, &lh, &until)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, unavailable(err)
	}
	if exists && lh != "" && lh != holder && until > now.UnixMilli() {
		return &Lease{Acquired: false, ExpiresAt: time.UnixMilli(until).UTC()}, nil
	}
	base := map[string]any{}
	if exists {
		json.Unmarshal([]byte(body), &base)
	}
	nb, err := checkBody(merge(base, data))
	if err != nil {
		return nil, err
	}
	var docs, size int64
	if err := tx.QueryRow(`SELECT docs, bytes FROM totals`).Scan(&docs, &size); err != nil {
		return nil, unavailable(err)
	}
	if !exists && docs >= maxDocs {
		return nil, quota("the artifact's database holds %d documents, the most it may", maxDocs)
	}
	grown := size - int64(len(body)) + int64(len(nb))
	if grown > maxDataBytes && len(nb) > len(body) {
		return nil, quota("the artifact's database would hold over %d MiB, the most it may", maxDataBytes>>20)
	}
	if !exists {
		docs++
	}
	if _, err := tx.Exec(`UPDATE totals SET docs = ?, bytes = ?`, docs, grown); err != nil {
		return nil, unavailable(err)
	}
	exp := now.Add(ttl)
	coll := p[:strings.LastIndex(p, "/")]
	if _, err := tx.Exec(`INSERT INTO docs(path, coll, body, version, updated, lease_holder, lease_until) VALUES(?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET body = excluded.body, version = excluded.version, updated = excluded.updated,
		lease_holder = excluded.lease_holder, lease_until = excluded.lease_until`,
		p, coll, string(nb), version+1, now.UnixMilli(), holder, exp.UnixMilli()); err != nil {
		return nil, unavailable(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, unavailable(err)
	}
	notify(db.id, p)
	return &Lease{Acquired: true, Version: version + 1, ExpiresAt: exp.UTC().Truncate(time.Millisecond), Holder: holder}, nil
}

// Stats is how much artifact id's store holds.
func Stats(id string) (docs int, bytes int64, err error) {
	h, err := handle(id, false)
	if err != nil || h == nil {
		return 0, 0, err
	}
	err = h.QueryRow(`SELECT docs, bytes FROM totals`).Scan(&docs, &bytes)
	return docs, bytes, err
}

// Collections are the store's collections, with how many documents each
// holds, for an agent finding its way.
func Collections(id string) (map[string]int, error) {
	h, err := handle(id, false)
	if err != nil || h == nil {
		return map[string]int{}, err
	}
	rows, err := h.Query(`SELECT coll, count(*) FROM docs GROUP BY coll ORDER BY coll`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var c string
		var n int
		if err := rows.Scan(&c, &n); err != nil {
			return nil, err
		}
		out[c] = n
	}
	return out, rows.Err()
}

// secretName is the key the page tokens are made with, made once, beside
// the artifacts and readable by the user alone.
const secretName = ".secret"

var (
	secretMu sync.Mutex
	secret   []byte
	// secretAt is the file secret was read from: the key is kept for the
	// folder it belongs to, not for whatever Dir names next
	secretAt string
)

// pageSecret is that key.
func pageSecret() ([]byte, error) {
	secretMu.Lock()
	defer secretMu.Unlock()
	p := filepath.Join(Dir(), secretName)
	if secret != nil && secretAt == p {
		return secret, nil
	}
	secret = nil
	if b, err := os.ReadFile(p); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
			secret, secretAt = k, p
			return k, nil
		}
	}
	defer lock()()
	if b, err := os.ReadFile(p); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
			secret, secretAt = k, p
			return k, nil
		}
	}
	k := make([]byte, 32)
	rand.Read(k)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteString(hex.EncodeToString(k)); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	secret, secretAt = k, p
	return k, nil
}

// PageToken is what artifact id's page sends to reach its store: only
// the page magpie served knows it, so another page on this computer, or
// another artifact's, can't read or write it.
func PageToken(id string) (string, error) {
	k, err := pageSecret()
	if err != nil {
		return "", err
	}
	at, err := addressOf(id)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("artifact-page\x00" + at))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// PageTokenOK is whether t is artifact id's page token.
func PageTokenOK(id, t string) bool {
	want, err := PageToken(id)
	return err == nil && t != "" && hmac.Equal([]byte(want), []byte(t))
}
