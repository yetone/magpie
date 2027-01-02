package sessions

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/appdir"
)

// TeleAgent keeps each account's sessions in the OpenCode-shaped
// users/<account>/teleagent.db, in WAL mode, under $XDG_DATA_HOME/TeleAgent
// or ~/.local/share/TeleAgent — on Windows too, where TeleAgent keeps it
// under %USERPROFILE%\.local\share\TeleAgent. Its message and part JSON has no
// id of its own: those are columns, so messages are given their id before the
// OpenCode parser sees them. Every account is a separate store, including when
// two stores use the same session id.
func teleAgentDir() string {
	if d := appdir.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "TeleAgent")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "TeleAgent")
}

// teleAgentDBPaths discovers stores without opening a database. Canonical paths
// keep a linked account and its real path from becoming two stores, and give
// public session ids a stable store prefix.
func teleAgentDBPaths() []string {
	paths, _ := SessionGlob(filepath.Join(teleAgentDir(), "users", "*", "teleagent.db"))
	sort.Strings(paths)
	seen := map[string]bool{}
	var out []string
	for _, path := range paths {
		if !fileExists(path) {
			continue
		}
		path = canonicalHermesPath(path)
		if !seen[path] {
			seen[path] = true
			out = append(out, path)
		}
	}
	sort.Strings(out)
	return out
}

func teleAgentDirs() []string {
	paths := teleAgentDBPaths()
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = filepath.Dir(path)
	}
	return out
}

func teleAgentStoreID(path string) string {
	sum := sha256.Sum256([]byte(canonicalHermesPath(path)))
	return "t" + hex.EncodeToString(sum[:8])
}

func teleAgentID(path, sid string) string { return teleAgentStoreID(path) + "-" + sid }

// teleAgentOpenDB is openDB, replaceable by a test proving that a denied store
// is never opened.
var teleAgentOpenDB = openDB

func teleAgentFiles() []file {
	if !Reads("teleagent") {
		return nil
	}
	var out []file
	for _, path := range teleAgentDBPaths() {
		rev := hermesRevision(path)
		db := teleAgentOpenDB(path)
		if db == nil {
			continue
		}
		out = append(out, teleAgentFilesIn(path, db, rev)...)
	}
	return out
}

func teleAgentFilesIn(path string, db *sql.DB, revision string) []file {
	prints := teleAgentPrintsFor(path, db, revision)
	out := openCodeDBFilesIn("teleagent", path, db, "COUNT(m.id)")
	storeID := teleAgentStoreID(path)
	for i := range out {
		f := &out[i]
		sid := f.m().sid // always the raw id, never the public namespaced one
		root := strings.TrimPrefix(f.key, "teleagent:")
		f.key = "teleagent:" + storeID + "-" + root
		f.path = path + "#" + url.QueryEscape(sid)
		f.readOnly = true
		f.w().rev = prints[sid]
	}
	return out
}

// teleAgentStore is the v1 OpenCode store with TeleAgent's null-safe session
// fields and ids injected into message documents. parts stays ocDB.parts.
type teleAgentStore struct{ ocDB }

func (s teleAgentStore) info(sid string) (ocInfo, bool) {
	var i ocInfo
	err := s.db.QueryRow(`SELECT id, COALESCE(parent_id, ''), COALESCE(directory, ''), COALESCE(title, ''), time_created, time_updated FROM session WHERE id = ?`, sid).
		Scan(&i.ID, &i.ParentID, &i.Directory, &i.Title, &i.Time.Created, &i.Time.Updated)
	return i, err == nil
}

func (s teleAgentStore) messages(sid string) [][]byte {
	rows, err := s.db.Query(`SELECT id, data FROM message WHERE session_id = ?`, sid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var id string
		var raw []byte
		var m ocMessage
		if rows.Scan(&id, &raw) != nil || json.Unmarshal(raw, &m) != nil {
			continue
		}
		m.ID = id
		if raw, err = json.Marshal(m); err == nil {
			out = append(out, raw)
		}
	}
	return out
}

// teleAgentPrinted is each store's per-session fingerprints at one database
// revision. A write moves the revision, but only sessions whose fingerprint
// moved are parsed again.
type teleAgentPrintSet struct {
	revision string
	prints   map[string]string
}

var teleAgentPrinted = struct {
	sync.Mutex
	stores map[string]teleAgentPrintSet
}{stores: map[string]teleAgentPrintSet{}}

func teleAgentPrintsFor(path string, db *sql.DB, revision string) map[string]string {
	teleAgentPrinted.Lock()
	defer teleAgentPrinted.Unlock()
	if revision == "" {
		delete(teleAgentPrinted.stores, path)
		return nil
	}
	if set, ok := teleAgentPrinted.stores[path]; ok && set.revision == revision {
		return set.prints
	}
	prints := teleAgentFingerprints(db)
	if prints != nil {
		teleAgentPrinted.stores[path] = teleAgentPrintSet{revision: revision, prints: prints}
	} else {
		delete(teleAgentPrinted.stores, path)
	}
	return prints
}

func forgetTeleAgentPrints() {
	teleAgentPrinted.Lock()
	teleAgentPrinted.stores = map[string]teleAgentPrintSet{}
	teleAgentPrinted.Unlock()
}

// teleAgentFingerprints tells each session's state by its own row and by how
// many messages and parts it has, their times and their sizes. TeleAgent's
// store is OpenCode's: a changed row gets a new time_updated, which the
// OpenCode reader goes by too. The documents themselves are not read: the
// database changes with every step of a running session, and reading them all
// each time took 13 times as long on a 300 MB store.
func teleAgentFingerprints(db *sql.DB) map[string]string {
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil
	}
	defer tx.Rollback()
	hashes := map[string]hash.Hash{}
	read := func(kind byte, query string, n int) bool {
		rows, err := tx.Query(query)
		if err != nil {
			return false
		}
		defer rows.Close()
		values := make([]sql.NullString, n)
		ptrs := make([]any, n)
		for i := range values {
			ptrs[i] = &values[i]
		}
		for rows.Next() {
			if rows.Scan(ptrs...) != nil {
				return false
			}
			sid := values[0].String
			h := hashes[sid]
			if h == nil {
				h = sha256.New()
				hashes[sid] = h
			}
			_, _ = h.Write([]byte{kind})
			for _, value := range values {
				if !value.Valid {
					_, _ = h.Write([]byte{0xff})
					continue
				}
				var size [8]byte
				binary.BigEndian.PutUint64(size[:], uint64(len(value.String)))
				_, _ = h.Write(size[:])
				_, _ = io.WriteString(h, value.String)
			}
		}
		return rows.Err() == nil
	}
	const rowsOf = `SELECT session_id, count(*), max(time_updated), total(time_updated), total(octet_length(data)) FROM `
	if !read('s', `SELECT id, COALESCE(parent_id, ''), COALESCE(directory, ''), COALESCE(title, ''), time_created, time_updated FROM session`, 6) ||
		!read('m', rowsOf+`message GROUP BY session_id`, 5) ||
		!read('p', rowsOf+`part GROUP BY session_id`, 5) {
		return nil
	}
	out := make(map[string]string, len(hashes))
	for sid, h := range hashes {
		sum := h.Sum(nil)
		out[sid] = "ta2:" + hex.EncodeToString(sum[:16])
	}
	return out
}
