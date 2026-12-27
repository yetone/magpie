package sessions

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// A search first brings the index up to date with the sessions there are.
// That asks of each only where it is and how far its file had got, so that
// is all the index lists of it (saidSession). A session is made whole, its
// title, its models and what it spent put together, when a search reads
// it: a search shows 20 of the thousands a long history has, and making
// each of them whole for it, and keeping them, was most of what it cost.

// saidSession is a session as the index lists it: where it is, and what
// says whether its file changed.
type saidSession struct {
	key       string // agent:id, what the index has it by
	agent, id string
	path      string
	last      time.Time
	size      int64   // the main file's
	total     int64   // its files' together
	mod       modTime // the newest of theirs
	// grow: its file is only ever added to (Claude Code's, Codex's), so
	// a longer one is read from where the last read ended
	grow bool
	// held: the index was seen to hold it as it is
	held   bool
	files  []file   // read under mu
	branch *Session // where it branched off (setBranch), nil for none
}

// sig is what a session whose file isn't only added to is told changed by.
func (ss *saidSession) sig() string {
	s := strconv.FormatInt(ss.total, 10) + "/" + strconv.FormatInt(int64(ss.mod), 10)
	if ss.agent == "kirocrew" || ss.agent == "teleagent" {
		s += "/" + ss.rev()
	}
	return s
}

func (ss *saidSession) rev() string {
	if (ss.agent != "kirocrew" && ss.agent != "teleagent") || len(ss.files) == 0 {
		return ""
	}
	return ss.files[0].m().rev
}

// as says whether ss is as was, listed before it, is.
func (ss *saidSession) as(was *saidSession) bool {
	if ss.path != was.path || ss.size != was.size || ss.grow != was.grow {
		return false
	}
	return ss.grow || ss.total == was.total && ss.mod == was.mod && ss.rev() == was.rev()
}

// saidSessions are every session whose conversation can be read, of the
// agents magpie may read, as the Sessions page lists them.
func saidSessions() []saidSession {
	readHermesAhead()
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	files := allFiles()
	refresh(files, files)
	groups := groupFiles(files)
	copies, branches := ccFamily(files)
	titles, orca := codexTitleOf(), orcaTitleOf()
	reads := currentReads()
	out := make([]saidSession, 0, len(groups.lists))
	var renamed map[string]int // keys that aren't their files', by the id in the file
	for _, fs := range groups.lists {
		f := &fs[0]
		if copies[f.key] != "" || f.path == "" || !HasTranscript(f.agent) || !reads.Reads(f.agent) {
			continue
		}
		if f.agent == "agy" && agyRowOnly(f.path) {
			continue // not readable
		}
		if !saidAnything(fs) {
			if _, ok := assembleListed(fs, noPrice, titles, orca); !ok {
				continue
			}
		}
		ss := saidSession{agent: f.agent, id: sessionID(fs), path: f.path, last: lastOf(fs), files: fs}
		if ss.key = f.key; len(ss.key) != len(ss.agent)+1+len(ss.id) || ss.key[len(ss.agent)+1:] != ss.id {
			ss.key = ss.agent + ":" + ss.id
			if renamed == nil {
				renamed = map[string]int{}
			}
			renamed[ss.key] = 0
		}
		for i := range fs {
			ss.total += fs[i].size
			ss.mod = max(ss.mod, fs[i].mod)
			if fs[i].path == ss.path {
				ss.size = fs[i].size
			}
		}
		if head := branches[f.key]; head != "" {
			var b Session
			setBranch(&b, head, map[string][]file{head: groups.of(head)})
			ss.branch = &b
		}
		ss.grow = saidGrows(ss.agent, ss.path)
		out = append(out, ss)
	}
	if renamed == nil {
		return out
	}
	// two of one id: the index holds one session of a key, so the one last
	// used is listed
	n := 0
	for i := range out {
		if at, ok := renamed[out[i].key]; ok {
			if at > 0 {
				if out[i].last.After(out[at-1].last) {
					out[at-1] = out[i]
				}
				continue
			}
			renamed[out[i].key] = n + 1
		}
		out[n] = out[i]
		n++
	}
	clear(out[n:])
	return out[:n]
}

func noPrice(string) *catalog.Price { return nil }

// saidAnything says that assembleListed lists the session of fs, by what
// its files alone say. One they say nothing of may still have a name.
func saidAnything(fs []file) bool {
	for i := range fs {
		f := &fs[i]
		adjusted := f.m().antigravityUsage
		if adjusted != nil {
			return true
		}
		st := cache[f.path]
		if st == nil {
			continue
		}
		if m := st.more(); f.main && (st.Title != "" || m.First != "" || m.Named != "" || m.Custom != "") {
			return true
		}
		for _, t := range st.Models.all() {
			if !t.zero() {
				return true
			}
		}
	}
	return false
}

// saidWhole makes the sessions listed whole.
func saidWhole(list []*saidSession) []Session {
	if len(list) == 0 {
		return nil
	}
	storeMu.RLock()
	defer storeMu.RUnlock()
	mu.Lock()
	defer mu.Unlock()
	loadCache()
	defer useDBs()()
	titles, orca := codexTitleOf(), orcaTitleOf()
	out := make([]Session, len(list))
	for i, ss := range list {
		s, _ := assembleListed(ss.files, noPrice, titles, orca)
		if b := ss.branch; b != nil {
			s.Role, s.ParentSession, s.BranchOf = b.Role, b.ParentSession, b.BranchOf
		}
		out[i] = s
	}
	return out
}

// saidGrows: a session whose file (linesFile) is only added to, line by line.
func saidGrows(agent, path string) bool {
	switch agent {
	case "claude", "qoder", "qoder-cn", "codex":
		return !packed(path)
	}
	return false
}

// saidTodo is a session the index doesn't hold as it is, and what it holds
// of it.
type saidTodo struct {
	ss  *saidSession
	row saidRow
	had bool
}

// saidRowsMost is how many sessions' rows are asked for one at a time;
// for more than that the whole table is read.
const saidRowsMost = 200

// saidUnheld marks those of list the index holds as they are, and returns the
// rest, and the keys the index holds of no session listed. was is the last
// list it was asked of, nil when what the index holds may have changed
// since: only the sessions that did since are looked up.
func saidUnheld(q saidConn, list, was []saidSession) (todo []saidTodo, gone []string) {
	next := 0                 // in was: the lists are in one order, but for what came and went
	var left map[string]int32 // was's not met yet, once they part
	for i := range list {
		ss := &list[i]
		var w *saidSession
		if left == nil && next < len(was) && was[next].key == ss.key {
			w = &was[next]
			next++
		} else if len(was) > 0 {
			if left == nil {
				left = make(map[string]int32, len(was)-next)
				for k := next; k < len(was); k++ {
					left[was[k].key] = int32(k)
				}
				next = len(was)
			}
			if k, ok := left[ss.key]; ok {
				w = &was[k]
				delete(left, ss.key)
			}
		}
		if ss.held = w != nil && w.held && ss.as(w); !ss.held {
			todo = append(todo, saidTodo{ss: ss})
		}
	}
	for k := range left {
		gone = append(gone, k)
	}
	for ; next < len(was); next++ {
		gone = append(gone, was[next].key)
	}
	ctx := context.Background()
	if was == nil || len(todo) > saidRowsMost {
		rows := map[string]saidRow{}
		if rs, err := q.QueryContext(ctx, `SELECT key, path, sig, upto FROM files`); err == nil {
			for rs.Next() {
				var k string
				var r saidRow
				if rs.Scan(&k, &r.path, &r.sig, &r.upto) == nil {
					rows[k] = r
				}
			}
			rs.Close()
		}
		for i := range todo {
			t := &todo[i]
			t.row, t.had = rows[t.ss.key]
		}
		if was == nil {
			for i := range list {
				delete(rows, list[i].key)
			}
			for k := range rows {
				gone = append(gone, k)
			}
		}
	} else if len(todo) > 0 {
		if st, err := q.PrepareContext(ctx, `SELECT path, sig, upto FROM files WHERE key = ?`); err == nil {
			for i := range todo {
				t := &todo[i]
				t.had = st.QueryRowContext(ctx, t.ss.key).Scan(&t.row.path, &t.row.sig, &t.row.upto) == nil
			}
			st.Close()
		}
	}
	todo = slices.DeleteFunc(todo, func(t saidTodo) bool {
		t.ss.held = t.had && saidSame(t.ss, t.row)
		return t.ss.held
	})
	// the newest first, so a search while the index is first made finds
	// the latest
	slices.SortStableFunc(todo, func(a, b saidTodo) int { return b.ss.last.Compare(a.ss.last) })
	return todo, gone
}

// saidSame says whether the index holds a session as it is now.
func saidSame(ss *saidSession, r saidRow) bool {
	if r.path != ss.path {
		return false
	}
	if ss.grow {
		return r.upto == ss.size || r.upto == lineEnd(ss.path, ss.size)
	}
	return r.sig == ss.sig()
}

// saidConn is the database, or the one connection to it a refresh asks
// and writes by.
type saidConn interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
}
