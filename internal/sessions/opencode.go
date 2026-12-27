package sessions

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
)

// OpenCode keeps a session as rows, not a file of lines: since 1.2 in its
// SQLite database (opencode.db: session, message and part tables, each
// message and part a JSON document), before that as JSON files under
// storage/ — session/<project>/<id>.json, message/<session>/<id>.json and
// part/<message>/<id>.json. The database is made from those files once,
// which stay behind, so where there is a database only it is read. An
// assistant message carries its model and its tokens, input without the
// cache and output without the reasoning. A subagent's work is a session
// of its own whose parent is the session it ran in, and counts there.
//
// OpenCode 2 keeps its sessions in the same database but in tables of its
// own (packages/core/src/session/sql.ts): session_v2, the session row as
// before (directory, a title that may be null, parent_id, time_created and
// _updated), and session_message, one row a message with its kind in type
// (user, assistant, synthetic, system, compaction, idle, …), its order in
// seq and the rest in data. A user message's data is its prompt, {text,
// files, …}, with no parts of its own; an assistant's has model {id,
// providerID, variant}, content (its text, reasoning and tools), cost,
// tokens {input, output, reasoning, cache {read, write}} counted as before,
// and time {created, completed} (packages/schema/src/session-message.ts,
// token-usage.ts). A compaction's data has its own tokens. On its first
// start OpenCode 2 copies every old session into these tables
// (packages/core/src/database/v1-migration.bun.ts, which records kv
// migration.v1-v2 {"phase":"completed"} when done) and leaves the old
// tables behind unwritten, so once it has, only the new tables are read;
// while it is under way, an old session not yet copied is read from the
// old ones.

// OpenCodeDir is OpenCode's data folder: $XDG_DATA_HOME/opencode, else
// ~/.local/share/opencode — on Windows too, where OpenCode keeps it there.
func OpenCodeDir() string {
	if d := appdir.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "opencode")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "opencode")
}

// openCodeDB is OpenCode's database: $OPENCODE_DB (a path in the data
// folder unless absolute), else opencode.db there.
func openCodeDB() string {
	if p := appdir.Getenv("OPENCODE_DB"); p != "" && p != ":memory:" {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(OpenCodeDir(), p)
	}
	return filepath.Join(OpenCodeDir(), "opencode.db")
}

// ocInfo is a session as OpenCode keeps it, a row or a file.
type ocInfo struct {
	ID        string `json:"id"`
	ParentID  string `json:"parentID"`
	Directory string `json:"directory"`
	Title     string `json:"title"`
	Time      struct {
		Created int64 `json:"created"`
		Updated int64 `json:"updated"`
	} `json:"time"`
}

// ocMessage is a message, a JSON document in either store.
type ocMessage struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	// ZCode's newer messages say modelId, which the key matches too (the
	// decoder takes a key in any case when none is spelt as it is)
	ModelID string `json:"modelID"`
	// the provider the reply came from: magpie's gateway is "magpie"
	ProviderID string `json:"providerID,omitempty"`
	// a reply's variant: the reasoning effort picked in OpenCode's model
	// menu for its prompt (high, max, low …; "default" or none when none
	// was). OpenCode 2 keeps it in model.variant (#680)
	Variant string `json:"variant,omitempty"`
	// what ended the reply, when something did: {name, data {message}}, or
	// in OpenCode 2 {type, message}
	Error json.RawMessage `json:"error,omitempty"`
	Time  struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
	Path *struct {
		Cwd string `json:"cwd"`
	} `json:"path"`
	Tokens *struct {
		Input     int `json:"input"`
		Output    int `json:"output"`
		Reasoning int `json:"reasoning"`
		Cache     struct {
			Read  int `json:"read"`
			Write int `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
	// ZCode: who a message is from; a prompt someone typed is a real_user's
	Semantics *struct {
		Origin string `json:"origin"`
	} `json:"semantics"`
	// OpenCode 2: the tools a reply called and the skills a message
	// brought in, as ocV2DB.messages reads them
	Calls []ocUse `json:"calls,omitempty"`
	// ZCode: where a message copied into another session came from
	// (zcDB.copied)
	Metadata *struct {
		ForkOrigin *struct {
			SessionID string `json:"sessionId"`
			MessageID string `json:"messageId"`
		} `json:"forkOrigin"`
	} `json:"metadata,omitempty"`
}

// ocUse is a tool called, or a skill brought in with no tool (Name "").
type ocUse struct {
	Name  string `json:"name,omitempty"`
	Skill string `json:"skill,omitempty"`
	At    int64  `json:"at,omitempty"`
}

// ocV2Calls is what an OpenCode 2 message's data says was called. A
// reply's content has a {"type":"tool","name",…,"state":{"input"}} for
// each tool, the skill tool's input {"id": <skill>}; a prompt whose skill
// was picked (@<skill> in the TUI) lists it in skills [{"id","name",…}];
// and a skill row, a skill brought in by itself
// (POST /api/experimental/session/{id}/skill), names it in skill.
func ocV2Calls(typ string, b []byte) []ocUse {
	var d struct {
		Content []struct {
			Type  string `json:"type"`
			Name  string `json:"name"`
			State struct {
				Input struct {
					ID string `json:"id"`
				} `json:"input"`
			} `json:"state"`
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
		} `json:"content"`
		Skills []struct {
			ID string `json:"id"`
		} `json:"skills"`
		Skill string `json:"skill"`
	}
	if json.Unmarshal(b, &d) != nil {
		return nil
	}
	var out []ocUse
	switch typ {
	case "assistant":
		for _, c := range d.Content {
			if c.Type != "tool" || c.Name == "" {
				continue
			}
			k := ""
			if c.Name == "skill" {
				k = c.State.Input.ID
			}
			out = append(out, ocUse{Name: c.Name, Skill: k, At: c.Time.Created})
		}
	case "user":
		for _, k := range d.Skills {
			if k.ID != "" {
				out = append(out, ocUse{Skill: k.ID})
			}
		}
	case "skill":
		if d.Skill != "" {
			out = append(out, ocUse{Skill: d.Skill})
		}
	}
	return out
}

// ocPart is a part of a message: only its text is looked at, for a title.
type ocPart struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Synthetic bool   `json:"synthetic"`
	Ignored   bool   `json:"ignored"`
}

// ocStore is where OpenCode keeps its sessions: its database or its files.
type ocStore interface {
	info(sid string) (ocInfo, bool)
	messages(sid string) [][]byte // in no set order
	parts(mid string) [][]byte    // in order
}

func ms(n int64) time.Time {
	if n <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(n)
}

// openCodeFiles are OpenCode's sessions, one "file" each: in the database
// its path is the database's and #<session id>, its size the count of its
// messages and its time that of the latest change to one; from the files
// its own file's path, the sum of its messages' sizes and the latest time.
func openCodeFiles() []file {
	if !Reads("opencode") {
		return nil
	}
	if db := openCodeDB(); fileExists(db) {
		return openCodeDBFiles("opencode", db)
	}
	return openCodeJSONFiles(filepath.Join(OpenCodeDir(), "storage"))
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// ocRoots gives each session the key of the session it ran under, the one
// at the top: a subagent's subagent counts there too.
func ocRoots(out []file, parent map[string]string) []file {
	for i := range out {
		root := out[i].m().sid
		for n := 0; parent[root] != "" && n < 64; n++ {
			root = parent[root]
		}
		out[i].key = out[i].agent + ":" + root
		out[i].w().parent = parent[out[i].m().sid]
		out[i].main = out[i].m().parent == ""
	}
	return out
}

// ---- the database -------------------------------------------------------------

// dbs are the databases open while List or Stats reads them, closed when
// the last of the reads using them is done (useDBs).
var dbs = map[string]*sql.DB{}

// dbUsers is how many reads use dbs now. A read lets mu go while it parses
// with them, and another read may then start and end: it must not close
// what the first is still reading (#2776).
var dbUsers int

// useDBs counts a read, with mu held, as a user of dbs until the release it
// returns is called, with mu held again; the last to go closes them.
func useDBs() (release func()) {
	dbUsers++
	return sync.OnceFunc(func() {
		if dbUsers--; dbUsers == 0 {
			closeDBs()
		}
	})
}

// Snapshot readers also remove their temporary database when a scan ends.
var dbCleanup = map[string]func(){}

func openDB(path string) *sql.DB {
	if db := dbs[path]; db != nil {
		return db
	}
	db, err := provider.OpenReadOnly(path)
	if err != nil {
		return nil
	}
	db.SetMaxOpenConns(4)
	dbs[path] = db
	return db
}

func closeDBs() {
	for p, db := range dbs {
		if done := dbCleanup[p]; done != nil {
			done()
			delete(dbCleanup, p)
		} else {
			db.Close()
		}
		delete(dbs, p)
	}
}

type ocDB struct{ db *sql.DB }

// openCodeDBFiles are the sessions in OpenCode's database, or ZCode's.
func openCodeDBFiles(agent, path string) []file {
	if !Reads(agent) {
		return nil
	}
	db := openDB(path)
	if db == nil {
		return nil
	}
	return openCodeDBFilesIn(agent, path, db, "COUNT(m.id)")
}

// openCodeDBFilesIn is openCodeDBFiles on a database already open, a
// session's size what the SQL size makes of its messages m.
func openCodeDBFilesIn(agent, path string, db *sql.DB, size string) []file {
	var store ocStore = ocDB{db}
	switch agent {
	case "zcode":
		store = zcDB{ocDB{db}}
	case "teleagent":
		store = teleAgentStore{ocDB{db}}
	}
	q := `SELECT s.id, COALESCE(s.parent_id, ''), s.time_updated, ` + size + `, COALESCE(MAX(m.time_updated), 0)
		FROM %s s LEFT JOIN %s m ON m.session_id = s.id %s GROUP BY s.id`
	parent := map[string]string{}
	old := fmt.Sprintf(q, "session", "message", "")
	var out []file
	if agent == "opencode" && ocHasTable(db, "session_v2") {
		out = ocDBRows(db, fmt.Sprintf(q, "session_v2", "session_message", ""), agent, path, ocV2DB{db}, parent)
		switch {
		case !ocHasTable(db, "session") || ocMigrated(db):
			old = ""
		default: // being copied over: what isn't yet
			old = fmt.Sprintf(q, "session", "message", "WHERE s.id NOT IN (SELECT id FROM session_v2)")
		}
	}
	if old != "" {
		out = append(out, ocDBRows(db, old, agent, path, store, parent)...)
	}
	return ocRoots(out, parent)
}

func ocDBRows(db *sql.DB, query, agent, path string, store ocStore, parent map[string]string) []file {
	rows, err := db.Query(query)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []file
	for rows.Next() {
		var id, par string
		var updated, n, last int64
		if rows.Scan(&id, &par, &updated, &n, &last) != nil {
			continue
		}
		parent[id] = par
		if agent == "zcode" { // a rename in the app is no change to the CLI's rows
			if t, ok := zcodeTaskOf(id); ok {
				updated = max(updated, t.updated)
			}
		}
		out = append(out, file{agent: agent, path: path + "#" + id, size: n, mod: modOf(ms(max(updated, last))), more: &fileMore{sid: id, oc: store}})
	}
	return out
}

func ocHasTable(db *sql.DB, name string) bool {
	var n int
	return db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n) == nil && n > 0
}

// ocMigrated is whether OpenCode 2 has copied every old session over.
func ocMigrated(db *sql.DB) bool {
	var b []byte
	if db.QueryRow(`SELECT value FROM kv WHERE key = 'migration.v1-v2'`).Scan(&b) != nil {
		return false
	}
	var v struct {
		Phase string `json:"phase"`
	}
	return json.Unmarshal(b, &v) == nil && v.Phase == "completed"
}

func (s ocDB) info(sid string) (ocInfo, bool) {
	var i ocInfo
	err := s.db.QueryRow(`SELECT id, COALESCE(parent_id, ''), directory, title, time_created, time_updated FROM session WHERE id = ?`, sid).
		Scan(&i.ID, &i.ParentID, &i.Directory, &i.Title, &i.Time.Created, &i.Time.Updated)
	return i, err == nil
}

func (s ocDB) rows(query, arg string) [][]byte {
	rows, err := s.db.Query(query, arg)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var b []byte
		if rows.Scan(&b) == nil {
			out = append(out, b)
		}
	}
	return out
}

func (s ocDB) messages(sid string) [][]byte {
	return s.rows(`SELECT data FROM message WHERE session_id = ?`, sid)
}

func (s ocDB) parts(mid string) [][]byte {
	return s.rows(`SELECT data FROM part WHERE message_id = ? ORDER BY id`, mid)
}

// ---- OpenCode 2's tables ------------------------------------------------------

// ocV2DB is OpenCode 2's session_v2 and session_message. Its messages are
// given as the older ones are, to be read the same way.
type ocV2DB struct{ db *sql.DB }

func (s ocV2DB) info(sid string) (ocInfo, bool) {
	var i ocInfo
	err := s.db.QueryRow(`SELECT id, COALESCE(parent_id, ''), directory, COALESCE(title, ''), time_created, time_updated FROM session_v2 WHERE id = ?`, sid).
		Scan(&i.ID, &i.ParentID, &i.Directory, &i.Title, &i.Time.Created, &i.Time.Updated)
	return i, err == nil
}

// messages are a session's prompts, replies, compactions and skills
// brought in by themselves: a reply's model is its model's id, a
// compaction's (which may name none) the one last replied with.
func (s ocV2DB) messages(sid string) [][]byte {
	rows, err := s.db.Query(`SELECT id, type, data FROM session_message
		WHERE session_id = ? AND type IN ('user', 'assistant', 'compaction', 'skill') ORDER BY seq`, sid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out [][]byte
	last, lastProvider, lastVariant := "", "", ""
	for rows.Next() {
		var id, typ string
		var b []byte
		if rows.Scan(&id, &typ, &b) != nil {
			continue
		}
		var m ocMessage
		var v struct {
			Model *struct {
				ID         string `json:"id"`
				ProviderID string `json:"providerID"`
				Variant    string `json:"variant"`
			} `json:"model"`
		}
		if json.Unmarshal(b, &m) != nil || json.Unmarshal(b, &v) != nil {
			continue
		}
		m.ID, m.Role, m.ModelID, m.ProviderID, m.Variant = id, "assistant", last, lastProvider, lastVariant
		if v.Model != nil && v.Model.ID != "" {
			m.ModelID, m.ProviderID, m.Variant = v.Model.ID, v.Model.ProviderID, v.Model.Variant
		}
		m.Calls = ocV2Calls(typ, b)
		switch typ {
		case "user", "skill":
			m.Role, m.ModelID, m.ProviderID, m.Variant, m.Tokens = typ, "", "", "", nil
		case "assistant":
			last, lastProvider, lastVariant = m.ModelID, m.ProviderID, m.Variant
		}
		if o, err := json.Marshal(m); err == nil {
			out = append(out, o)
		}
	}
	return out
}

// parts are a prompt's words, which OpenCode 2 keeps in the prompt itself.
func (s ocV2DB) parts(mid string) [][]byte {
	var b []byte
	if s.db.QueryRow(`SELECT data FROM session_message WHERE id = ? AND type = 'user'`, mid).Scan(&b) != nil {
		return nil
	}
	var u struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(b, &u) != nil {
		return nil
	}
	p, _ := json.Marshal(ocPart{Type: "text", Text: u.Text})
	return [][]byte{p}
}

// ---- the files ----------------------------------------------------------------

type ocFiles struct{ root string } // storage/

func openCodeJSONFiles(root string) []file {
	if !Reads("opencode") {
		return nil
	}
	infos, _ := filepath.Glob(filepath.Join(root, "session", "*", "*.json"))
	store := ocFiles{root}
	var out []file
	parent := map[string]string{}
	for _, p := range infos {
		b, err := os.ReadFile(p)
		var i ocInfo
		if err != nil || json.Unmarshal(b, &i) != nil || i.ID == "" {
			continue
		}
		f := file{agent: "opencode", path: p, more: &fileMore{sid: i.ID, oc: store}}
		if !stat(&f) {
			continue
		}
		// a message's file is written again as its reply goes on
		f.size = 0
		if es, err := os.ReadDir(filepath.Join(root, "message", i.ID)); err == nil {
			for _, e := range es {
				if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
					f.size += fi.Size()
					if fi.ModTime().After(f.mod.Time()) {
						f.mod = modOf(fi.ModTime())
					}
				}
			}
		}
		parent[i.ID] = i.ParentID
		out = append(out, f)
	}
	return ocRoots(out, parent)
}

func (s ocFiles) info(sid string) (ocInfo, bool) {
	ps, _ := filepath.Glob(filepath.Join(s.root, "session", "*", sid+".json"))
	for _, p := range ps {
		var i ocInfo
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &i) == nil {
			return i, true
		}
	}
	return ocInfo{}, false
}

func (s ocFiles) docs(dir string) [][]byte {
	ps, _ := filepath.Glob(filepath.Join(s.root, dir, "*.json"))
	sort.Strings(ps)
	var out [][]byte
	for _, p := range ps {
		if b, err := os.ReadFile(p); err == nil {
			out = append(out, b)
		}
	}
	return out
}

func (s ocFiles) messages(sid string) [][]byte { return s.docs(filepath.Join("message", sid)) }
func (s ocFiles) parts(mid string) [][]byte    { return s.docs(filepath.Join("part", mid)) }

// ---- reading a session --------------------------------------------------------

// parseOpenCode reads a session whole: a message's usage is written in
// place as its reply goes on, so there is no reading on from before.
func parseOpenCode(f file) *state {
	if w, ok := f.m().oc.(wslOCStore); ok {
		return w.parse(f)
	}
	s := &state{Size: f.size, Mod: f.mod.UnixNano()}
	if f.m().oc == nil {
		return s
	}
	info, ok := f.m().oc.info(f.m().sid)
	if !ok {
		return s
	}
	s.ID, s.Cwd = info.ID, info.Directory
	if t := title(info.Title); t != "" && !ocDefaultTitle(t) {
		s.own().Named = t
	}
	var msgs []ocMessage
	for _, b := range f.m().oc.messages(f.m().sid) {
		var m ocMessage
		if json.Unmarshal(b, &m) == nil {
			msgs = append(msgs, m)
		}
	}
	sort.SliceStable(msgs, func(i, j int) bool {
		if msgs[i].Time.Created != msgs[j].Time.Created {
			return msgs[i].Time.Created < msgs[j].Time.Created
		}
		return msgs[i].ID < msgs[j].ID
	})
	s.saw(ms(info.Time.Created), f.main)
	for _, m := range msgs {
		at := ms(m.Time.Created)
		s.saw(at, f.main)
		for _, c := range m.Calls {
			s.tool(cmp.Or(ms(c.At), at), c.Name, c.Skill)
		}
		switch m.Role {
		case "user":
			if typed := m.Semantics == nil || m.Semantics.Origin == "" || m.Semantics.Origin == "real_user"; typed && f.main && s.Title == "" && s.more().First == "" {
				ocTitle(s, f.m().oc.parts(m.ID))
			}
		case "assistant":
			if done := ms(m.Time.Completed); !done.IsZero() {
				s.saw(done, f.main)
				at = done
			}
			if s.Cwd == "" && m.Path != nil {
				s.Cwd = m.Path.Cwd
			}
			if z, ok := f.m().oc.(zcDB); ok && z.copied(m) {
				continue // the original's session counts it
			}
			if t := m.Tokens; t != nil && m.ModelID != "" {
				u := Tokens{Input: t.Input, Output: t.Output + t.Reasoning, CacheRead: t.Cache.Read, CacheWrite: t.Cache.Write}
				if f.agent == "zcode" {
					// the AI SDK's counts: input with the cache, output with the reasoning
					u.Input, u.Output = max(0, t.Input-t.Cache.Read-t.Cache.Write), t.Output
				}
				s.useAt(at, m.ModelID, u)
			}
		}
	}
	if f.agent == "teleagent" {
		s.own().DBRevision = f.m().rev
	}
	return s
}

// ocTitle takes a session's title from its first prompt: the words typed,
// not what OpenCode put in beside them (a file read, a command's template).
func ocTitle(s *state, parts [][]byte) {
	var typed, other []string
	for _, b := range parts {
		var p ocPart
		if json.Unmarshal(b, &p) != nil || p.Type != "text" || p.Ignored || strings.TrimSpace(p.Text) == "" {
			continue
		}
		if p.Synthetic {
			other = append(other, p.Text)
		} else {
			typed = append(typed, p.Text)
		}
	}
	if t := strings.Join(typed, " "); strings.HasPrefix(strings.TrimSpace(t), "<") {
		s.own().First = untagged(t)
	} else {
		s.Title = title(t)
	}
	if s.Title == "" && s.more().First == "" {
		s.own().First = untagged(strings.Join(other, " "))
	}
}

// ocDefaultTitle is the title OpenCode gives a session before it names it.
func ocDefaultTitle(t string) bool {
	return strings.HasPrefix(t, "New session - ") || strings.HasPrefix(t, "Child session - ")
}
