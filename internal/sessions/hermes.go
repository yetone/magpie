package sessions

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/provider"
)

// Hermes stores canonical, non-overlapping input/cache buckets. Reasoning is
// already included in output. session_model_usage includes auxiliary tasks and
// multiple billing routes; sessions supplies only unattributed main-loop usage.
// These tables contain aggregates, not individual API request usage.
func HermesDir() string {
	return filepath.Clean(appdir.HermesHome())
}

// HermesDirs includes the default store and live named profiles. A selected
// profile home resolves back to its root, as Hermes's profile resolver does.
func HermesDirs() []string {
	root := HermesDir()
	if filepath.Base(filepath.Dir(root)) == "profiles" {
		root = filepath.Dir(filepath.Dir(root))
	}
	dirs := []string{root}
	for _, e := range readDirectory(filepath.Join(root, "profiles")) {
		if !strings.HasPrefix(e.Name(), ".") && dirent.IsFolder(filepath.Join(root, "profiles"), e) {
			dirs = append(dirs, filepath.Join(root, "profiles", e.Name()))
		}
	}
	out := []string{}
	seen := map[string]bool{}
	for _, dir := range dirs {
		path := canonicalHermesPath(filepath.Join(dir, "state.db"))
		if fileExists(path) && !seen[path] {
			seen[path] = true
			out = append(out, filepath.Dir(path))
		}
	}
	return out
}

// canonicalHook, when a test sets it, runs on each canonicalHermesPath.
var canonicalHook func()

func canonicalHermesPath(path string) string {
	if canonicalHook != nil {
		canonicalHook()
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return filepath.Clean(path)
}

func hermesID(path, sid string) string { return hermesStoreID(path) + "-" + sid }

// hermesStoreID is what a store's session ids begin with. Include the store
// even for the default profile so selecting another home cannot collide
// with a previously indexed store or a copied session id. Resolving the
// path walks every folder in it (EvalSymlinks), so it is done once per
// store, not once per session.
func hermesStoreID(path string) string {
	h := sha256.Sum256([]byte(canonicalHermesPath(path)))
	return "h" + hex.EncodeToString(h[:8])
}

type hermesDB struct {
	db                        *sql.DB
	sessions, messages, usage map[string]bool
	revision                  string
}

// WAL writes do not touch the main database file. Include both files in the
// cache identity, including WAL removal or truncation after a checkpoint.
func hermesRevision(path string) string {
	var parts []string
	for _, p := range []string{path, path + "-wal"} {
		info, err := os.Stat(p)
		if err != nil {
			if p == path || !os.IsNotExist(err) {
				return "" // an unknown revision is never reused
			}
			parts = append(parts, "absent")
			continue
		}
		if p != path && info.Size() == 0 {
			// an empty WAL holds no change: one magpie's own read-only
			// open leaves behind while the app is shut moved it once
			parts = append(parts, "absent")
			continue
		}
		parts = append(parts, strconv.FormatInt(info.Size(), 10), strconv.FormatInt(info.ModTime().UnixNano(), 10))
	}
	return strings.Join(parts, ":")
}

// hermesListing is what a listing takes from a store: its sessions, each
// with when it was last at work, and their fingerprints (nil when they
// could not be read: then no session's parse is reused).
type hermesListing struct {
	revision string    // the store's, before it was read
	began    time.Time // when the read began
	stood    time.Time // when the store was last seen as read here
	rows     []hermesSeen
	prints   map[string]string
}

type hermesSeen struct {
	sid string
	mod time.Time
}

// hermesHeld is each store as last read.
var hermesHeld = struct {
	sync.Mutex
	stores map[string]hermesListing
}{stores: map[string]hermesListing{}}

// hermesHeldOf is the store at path as last read, and whether it stands so
// still at revision.
func hermesHeldOf(path, revision string) (l hermesListing, stands bool) {
	hermesHeld.Lock()
	defer hermesHeld.Unlock()
	l, ok := hermesHeld.stores[path]
	if !ok || l.revision != revision {
		return l, false
	}
	l.stood = time.Now()
	hermesHeld.stores[path] = l
	return l, true
}

func forgetHermes() {
	hermesHeld.Lock()
	hermesHeld.stores = map[string]hermesListing{}
	hermesHeld.Unlock()
}

// hermesFresh is how long ago a store may last have stood as it was read
// and still be listed so with mu held, though Hermes has written since: the
// lister's own call to readHermesAhead read it, or found it so.
const hermesFresh = 30 * time.Second

// hermesReading has one caller of readHermesAhead read a store at a time.
var hermesReading sync.Mutex

// hermesReadHook, when a test sets it, runs as a store is read.
var hermesReadHook func()

// readHermesAhead reads each store Hermes wrote since it was last read.
// Every caller of allFiles calls it first, before it takes mu or storeMu:
// a store is read whole (fingerprints), which takes seconds on one of
// hundreds of MB, and read with mu held it kept every other session read
// waiting, the Usage page's requests among them (#11900). It reads on a
// handle of its own: dbs are mu's.
func readHermesAhead() { readHermesSince(time.Now()) }

// readHermesSince is readHermesAhead for a caller that came at asked.
func readHermesSince(asked time.Time) {
	if !Reads("hermes") {
		return
	}
	for _, dir := range HermesDirs() {
		path := filepath.Join(dir, "state.db")
		current := func() bool {
			rev := hermesRevision(path)
			if rev == "" { // no store, or one hermesFiles reads itself
				return true
			}
			// a read begun since this call came is as new as it needs,
			// though Hermes has written again: callers in line share it
			l, stands := hermesHeldOf(path, rev)
			return stands || l.began.After(asked)
		}
		if current() {
			continue
		}
		func() {
			hermesReading.Lock()
			defer hermesReading.Unlock()
			if current() { // read by another caller in the meantime
				return
			}
			db, err := provider.OpenReadOnly(path)
			if err != nil {
				return
			}
			defer db.Close()
			store := newHermesDB(db)
			store.revision = hermesRevision(path)
			if store.sessions["id"] {
				store.list(path)
			}
		}()
	}
}

// listing is the store at path as last read, or read now when it changed
// since and no readHermesAhead has just read it.
func (h *hermesDB) listing(path string) hermesListing {
	if h.revision != "" {
		if l, stands := hermesHeldOf(path, h.revision); stands || time.Since(l.stood) < hermesFresh {
			return l
		}
	}
	return h.list(path)
}

// list reads the store at path, and holds what it read unless some of it
// could not be.
func (h *hermesDB) list(path string) hermesListing {
	if hermesReadHook != nil {
		hermesReadHook()
	}
	l := hermesListing{revision: h.revision, began: time.Now(), prints: h.fingerprints()}
	rows, ok := h.rows()
	l.rows, l.stood = rows, time.Now()
	hermesHeld.Lock()
	defer hermesHeld.Unlock()
	if ok && l.prints != nil && l.revision != "" {
		hermesHeld.stores[path] = l
	} else {
		delete(hermesHeld.stores, path)
	}
	return l
}

// fingerprints is, for each session, what parseHermes reads of it in a few
// values: its sessions row, and over its messages and usage rows a count,
// the ids, and the sums of every read column's values or byte lengths. A
// row added, removed or rewritten in place (active and compacted flipped
// by a rewind or a compaction, a tool call's content filled in later)
// moves it. Any write moves the whole store's revision, and parsing every
// session again on each one read, de-duplicated and decoded every message
// Hermes ever kept, again and again while it ran (#2776); this reads only
// the tables' pages, in SQLite. A rewrite to text of the very same length,
// with no other column moving, is the one change it can miss. nil when any
// of it could not be read.
func (h *hermesDB) fingerprints() map[string]string {
	if !h.sessions["id"] {
		return nil
	}
	tx, err := h.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil
	}
	defer tx.Rollback()
	parts := map[string][]string{}
	read := func(table, query string) bool {
		rows, err := tx.Query(query)
		if err != nil {
			return false
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			return false
		}
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if rows.Scan(ptrs...) != nil {
				return false
			}
			var b strings.Builder
			b.WriteString(table)
			b.WriteByte(':')
			for _, v := range vals[1:] {
				if v.Valid {
					b.WriteString(strconv.Quote(v.String))
				} else {
					b.WriteString("~")
				}
				b.WriteByte(',')
			}
			parts[vals[0].String] = append(parts[vals[0].String], b.String())
		}
		return rows.Err() == nil
	}
	// metadata()'s columns, as it reads them
	if !read("s", "SELECT id, "+hermesSelect(h.sessions, []string{"title", "cwd", "model", "billing_provider"}, "''")+", "+
		hermesSelect(h.sessions, []string{"started_at", "ended_at", "last_activity_at", "input_tokens", "output_tokens",
			"cache_read_tokens", "cache_write_tokens", "reasoning_tokens", "api_call_count"}, "0")+" FROM sessions") {
		return nil
	}
	column := func(cols map[string]bool, name string) string {
		if cols[name] {
			return name
		}
		return "NULL"
	}
	if h.messages["session_id"] {
		q := []string{"session_id", "count(*)", "max(" + hermesExpr(h.messages, "id", "rowid") + ")", "total(" + hermesExpr(h.messages, "id", "rowid") + ")"}
		for _, c := range []string{"timestamp", "active", "compacted"} {
			q = append(q, "total("+column(h.messages, c)+")")
		}
		for _, c := range []string{"role", "content", "tool_calls", "tool_call_id", "tool_name", "display_kind", "display_metadata"} {
			q = append(q, "total(octet_length("+column(h.messages, c)+"))")
		}
		if !read("m", "SELECT "+strings.Join(q, ", ")+" FROM messages GROUP BY session_id") {
			return nil
		}
	}
	if h.usage["session_id"] {
		q := []string{"session_id", "count(*)"}
		for _, c := range []string{"input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "reasoning_tokens", "api_call_count", "last_seen"} {
			q = append(q, "total("+column(h.usage, c)+")")
		}
		for _, c := range []string{"model", "billing_provider", "task"} {
			q = append(q, "total(octet_length("+column(h.usage, c)+"))", "max("+column(h.usage, c)+")", "min("+column(h.usage, c)+")")
		}
		if !read("u", "SELECT "+strings.Join(q, ", ")+" FROM session_model_usage GROUP BY session_id") {
			return nil
		}
	}
	out := make(map[string]string, len(parts))
	for sid, p := range parts {
		sum := sha256.Sum256([]byte(strings.Join(p, "|")))
		out[sid] = "fp1:" + hex.EncodeToString(sum[:16])
	}
	return out
}

type hermesQuery interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

// Only fixed table and column names below are interpolated. Values use bind
// parameters; absent columns on older schemas become harmless defaults.
func hermesColumns(db *sql.DB, table string) map[string]bool {
	cols := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var cid, required, pk int
		var name, kind string
		var def any
		if rows.Scan(&cid, &name, &kind, &required, &def, &pk) == nil {
			cols[name] = true
		}
	}
	return cols
}

func newHermesDB(db *sql.DB) *hermesDB {
	return &hermesDB{
		db:       db,
		sessions: hermesColumns(db, "sessions"),
		messages: hermesColumns(db, "messages"),
		usage:    hermesColumns(db, "session_model_usage"),
	}
}

func hermesExpr(cols map[string]bool, name, fallback string) string {
	if cols[name] {
		return "COALESCE(" + name + ", " + fallback + ")"
	}
	return fallback
}

func hermesSelect(cols map[string]bool, names []string, fallback string) string {
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = hermesExpr(cols, name, fallback)
	}
	return strings.Join(parts, ", ")
}

// rows is each session in the store with when it was last at work, and
// whether all of them were read.
func (h *hermesDB) rows() ([]hermesSeen, bool) {
	messageLast, usageLast, joins := "0", "0", ""
	if h.messages["session_id"] && h.messages["timestamp"] {
		messageLast = "COALESCE(m.last, 0)"
		joins += " LEFT JOIN (SELECT session_id, MAX(timestamp) AS last FROM messages GROUP BY session_id) m ON m.session_id = sessions.id"
	}
	if h.usage["session_id"] && h.usage["last_seen"] {
		usageLast = "COALESCE(u.last, 0)"
		joins += " LEFT JOIN (SELECT session_id, MAX(last_seen) AS last FROM session_model_usage GROUP BY session_id) u ON u.session_id = sessions.id"
	}
	query := "SELECT sessions.id, " + hermesSelect(
		h.sessions,
		[]string{"started_at", "ended_at", "last_activity_at"},
		"0",
	) + ", " + messageLast + ", " + usageLast + " FROM sessions" + joins
	rows, err := h.db.Query(query)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	// an id stored once as TEXT and once as BLOB is two rows under a
	// TEXT primary key and one string here: it is one session, as
	// late as the later of them (#2932)
	var out []hermesSeen
	at := map[string]int{}
	for rows.Next() {
		var sid string
		var start, end, last, messageAt, usageAt float64
		if rows.Scan(&sid, &start, &end, &last, &messageAt, &usageAt) != nil || sid == "" {
			continue
		}
		mod := hermesTime(max(start, end, last, messageAt, usageAt))
		if i, ok := at[sid]; ok {
			if mod.After(out[i].mod) {
				out[i].mod = mod
			}
			continue
		}
		at[sid] = len(out)
		out = append(out, hermesSeen{sid, mod})
	}
	return out, rows.Err() == nil
}

// hermesFiles is each session in Hermes' stores, with mu held. Its caller
// calls readHermesAhead before it takes mu.
func hermesFiles() []file {
	if !Reads("hermes") {
		return nil
	}
	var out []file
	for _, dir := range HermesDirs() {
		path := filepath.Join(dir, "state.db")
		db := openDB(path)
		if db == nil {
			continue
		}
		store := newHermesDB(db)
		store.revision = hermesRevision(path)
		if !store.sessions["id"] {
			continue
		}
		l := store.listing(path)
		storeID := hermesStoreID(path)
		for _, r := range l.rows {
			out = append(out, file{
				agent:    "hermes",
				key:      "hermes:" + storeID + "-" + r.sid,
				path:     path + "#" + url.QueryEscape(r.sid),
				main:     true,
				mod:      modOf(r.mod),
				readOnly: true,
				more: &fileMore{
					sid:    r.sid,
					hermes: store,
					rev:    l.prints[r.sid], // "" when unknown: parsed again
				},
			})
		}
	}
	return out
}

func hermesTime(seconds float64) time.Time {
	if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return time.Time{}
	}
	whole, fraction := math.Modf(seconds)
	return time.Unix(int64(whole), int64(fraction*1e9))
}

type hermesUsage struct {
	model, upstream, task string
	Tokens
	reasoning, calls int
	last             float64
}

func (h *hermesDB) usages(q hermesQuery, sid string, fallback hermesUsage) ([]hermesUsage, error) {
	if !h.usage["session_id"] || !h.usage["model"] {
		return []hermesUsage{fallback}, nil
	}
	query := "SELECT " + hermesSelect(
		h.usage,
		[]string{"model", "billing_provider", "task"},
		"''",
	) + ", " + hermesSelect(
		h.usage,
		[]string{
			"input_tokens",
			"output_tokens",
			"cache_read_tokens",
			"cache_write_tokens",
			"reasoning_tokens",
			"api_call_count",
			"last_seen",
		},
		"0",
	) + " FROM session_model_usage WHERE session_id = ?"
	rows, err := q.Query(query, sid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []hermesUsage
	for rows.Next() {
		var u hermesUsage
		if err := rows.Scan(
			&u.model,
			&u.upstream,
			&u.task,
			&u.Input,
			&u.Output,
			&u.CacheRead,
			&u.CacheWrite,
			&u.reasoning,
			&u.calls,
			&u.last,
		); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		out = append(out, fallback)
	} else if h.usage["task"] {
		// Auxiliary rows (task != '') are not included in Hermes's sessions
		// counters. Reconcile only against main-loop rows so an aux-only set
		// cannot hide the main total, while already attributed main usage is
		// subtracted exactly once.
		var main hermesUsage
		for _, u := range out {
			if u.task == "" {
				main.Tokens.add(u.Tokens)
				main.reasoning += u.reasoning
				main.calls += u.calls
			}
		}
		residual := fallback
		residual.Input = max(0, fallback.Input-main.Input)
		residual.Output = max(0, fallback.Output-main.Output)
		residual.CacheRead = max(0, fallback.CacheRead-main.CacheRead)
		residual.CacheWrite = max(0, fallback.CacheWrite-main.CacheWrite)
		residual.reasoning = max(0, fallback.reasoning-main.reasoning)
		residual.calls = max(0, fallback.calls-main.calls)
		if !residual.Tokens.zero() || residual.reasoning != 0 || residual.calls != 0 {
			out = append(out, residual)
		}
	}
	return out, nil
}

func (h *hermesDB) metadata(q hermesQuery, sid string, s *state) (hermesUsage, error) {
	var u hermesUsage
	var start, end, last float64
	query := "SELECT " + hermesSelect(
		h.sessions,
		[]string{"title", "cwd", "model", "billing_provider"},
		"''",
	) + ", " + hermesSelect(
		h.sessions,
		[]string{
			"started_at",
			"ended_at",
			"last_activity_at",
			"input_tokens",
			"output_tokens",
			"cache_read_tokens",
			"cache_write_tokens",
			"reasoning_tokens",
			"api_call_count",
		},
		"0",
	) + " FROM sessions WHERE id = ?"
	err := q.QueryRow(query, sid).Scan(&s.Title, &s.Cwd, &u.model, &u.upstream, &start, &end, &last, &u.Input, &u.Output, &u.CacheRead, &u.CacheWrite, &u.reasoning, &u.calls)
	s.Title = title(s.Title)
	s.Start, s.Last = hermesTime(start), hermesTime(max(start, end, last))
	u.last = max(start, end, last)
	return u, err
}

type hermesMessage struct {
	role, content, tools string
	at                   float64
	id                   int64
	// toolName and displayKind are the row's; reasoning is read only for
	// a transcript (eachMessageOf with words)
	toolName, displayKind, reasoning string
}

func (h *hermesDB) eachMessage(q hermesQuery, sid string, fn func(hermesMessage)) error {
	return h.eachMessageOf(q, sid, false, fn)
}

// eachMessageOf is eachMessage reading each assistant row's reasoning too
// when words is set, for a transcript.
func (h *hermesDB) eachMessageOf(q hermesQuery, sid string, words bool, fn func(hermesMessage)) error {
	if !h.messages["session_id"] || !h.messages["role"] {
		return nil
	}
	// Match Hermes's display identity, including NULL versus empty tool fields.
	// Content alone would collapse legitimate repeated turns and tool results.
	type identity struct {
		role, content, tools, toolID, toolName sql.NullString
		at                                     float64
	}
	column := func(name string) string {
		if h.messages[name] {
			return name
		}
		return "NULL"
	}
	reasoning := "NULL"
	if words {
		// Hermes keeps an assistant's reasoning in reasoning, or in
		// reasoning_content where the provider named it so
		switch {
		case h.messages["reasoning"] && h.messages["reasoning_content"]:
			reasoning = "COALESCE(NULLIF(reasoning, ''), reasoning_content)"
		case h.messages["reasoning"]:
			reasoning = "reasoning"
		case h.messages["reasoning_content"]:
			reasoning = "reasoning_content"
		}
	}
	query := "SELECT " + strings.Join([]string{
		column("role"), column("content"), column("tool_calls"),
		column("tool_call_id"), column("tool_name"), column("display_kind"),
	}, ", ") + ", " + reasoning + ", " + hermesExpr(h.messages, "timestamp", "0") +
		", " + hermesExpr(h.messages, "active", "1") +
		", " + hermesExpr(h.messages, "id", "rowid") +
		" FROM messages WHERE session_id = ?"
	if h.messages["active"] {
		query += " AND (COALESCE(active, 1) != 0"
		if h.messages["compacted"] {
			query += " OR COALESCE(compacted, 0) != 0"
		}
		query += ")"
	}
	if h.messages["display_metadata"] {
		// Native display projections omit model-only scaffolding. Old schemas
		// have no metadata column, and malformed legacy JSON remains visible.
		query += " AND COALESCE(json_extract(CASE WHEN json_valid(display_metadata) THEN display_metadata ELSE '{}' END, '$.model_only'), 0) = 0"
	}
	query += " ORDER BY " + hermesExpr(h.messages, "id", "rowid")
	rows, err := q.Query(query, sid)
	if err != nil {
		return err
	}
	defer rows.Close()
	type representative struct {
		message hermesMessage
		active  int
	}
	seen := map[identity]int{}
	var messages []representative
	for rows.Next() {
		var key identity
		var m hermesMessage
		var displayKind, thought sql.NullString
		var active int
		if err := rows.Scan(&key.role, &key.content, &key.tools, &key.toolID, &key.toolName, &displayKind, &thought, &key.at, &active, &m.id); err != nil {
			return err
		}
		m.role, m.content, m.tools, m.at = key.role.String, key.content.String, key.tools.String, key.at
		m.toolName, m.displayKind, m.reasoning = key.toolName.String, displayKind.String, thought.String
		if m.role == "user" && key.content.Valid {
			key.content.String = hermesDisplayContent(m.content, displayKind.String)
		}
		if i, ok := seen[key]; ok {
			current := messages[i]
			if active > current.active || active == current.active && m.id > current.message.id {
				messages[i] = representative{m, active}
			}
		} else {
			seen[key] = len(messages)
			messages = append(messages, representative{m, active})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// A copied tail retains its first row's place, even if its selected live
	// representative was inserted after later turns in another generation.
	for _, r := range messages {
		fn(r.message)
	}
	return nil
}

// parseHermes uses a read transaction for a consistent snapshot while the
// writer runs in WAL mode. The connection opens in mode=ro, which does not
// modify state.db itself; SQLite may create an empty state.db-wal and a
// state.db-shm when the store was cleanly closed. Cache identity includes
// the WAL: usage and titles can change without a DB-file mtime change.
func parseHermes(f file) *state {
	s := &state{Size: f.size, Mod: f.mod.UnixNano()}
	if f.m().hermes == nil {
		return s
	}
	// The connection enforces mode=ro; the transaction needs only a snapshot.
	tx, err := f.m().hermes.db.BeginTx(context.Background(), nil)
	if err != nil {
		return s
	}
	defer tx.Rollback()
	u, err := f.m().hermes.metadata(tx, f.m().sid, s)
	if err != nil {
		return &state{}
	}
	// Activity comes from message gaps, not the entire duration of the session.
	last := s.Last
	s.Last = s.Start
	if err := f.m().hermes.eachMessage(tx, f.m().sid, func(m hermesMessage) {
		at := hermesTime(m.at)
		s.saw(at, true)
		d := s.day(dateOf(at))
		switch m.role {
		case "user":
			d.Prompts++
			if s.Title == "" {
				s.Title = title(hermesText(m.content))
			}
		case "assistant":
			d.Replies++
			for _, tool := range hermesTools(m.tools) {
				s.tool(at, tool.Function.Name, "")
			}
		}
	}); err != nil {
		return &state{}
	}
	if last.After(s.Last) {
		s.Last = last
	}
	usage, err := f.m().hermes.usages(tx, f.m().sid, u)
	if err != nil {
		return &state{}
	}
	for _, u := range usage {
		at := hermesTime(u.last)
		if at.IsZero() {
			at = s.Last
		}
		s.useAt(at, u.model, u.Tokens)
		if at.After(s.Last) {
			s.Last = at
		}
	}
	s.own().DBRevision = f.m().rev
	return s
}

type hermesTool struct {
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

func hermesTools(raw string) []hermesTool {
	var tools []hermesTool
	_ = json.Unmarshal([]byte(raw), &tools)
	return tools
}

func hermesText(raw string) string {
	encoded, ok := strings.CutPrefix(raw, "\x00json:")
	if !ok {
		return raw
	}
	raw = encoded
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(raw), &parts) == nil {
		var text []string
		for _, p := range parts {
			if p.Type == "text" {
				text = append(text, p.Text)
			}
		}
		return strings.Join(text, "\n")
	}
	return raw
}
