package sessions

import (
	"cmp"
	"context"
	"database/sql"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yetone/magpie/internal/provider"
)

// Dim keeps every session in one database and writes it while a session
// runs, so the database changes on nearly every poll, and a listing that
// added up every event (millions in a store used for a while) took
// seconds a pass, under mu, which every agent's read waits for
// (yyhhyyyyyy on X). So what each line of a session adds up to is kept
// (dimIdx), and a pass reads only what Dim wrote since:
//
//   - each line's head (timeline_branches.sequence), which Dim moves in
//     the transaction that writes to the line, so a line whose head
//     stands has no row it didn't have;
//   - of a line whose head moved, its rows from the last one counted on,
//     a range of the table's key (session_id, branch_id, sequence). Dim
//     grows a line's last row in place (a run of deltas, timeline.rs'
//     extend), so that row's share is taken back out and it is read
//     again; a line that went back (a head below the one counted, or its
//     last row gone) is read whole.
//
// A pass reads at most dimInline sequences itself. More (the first pass,
// or a store Dim wrote a great deal to since) is read behind, on a
// connection of its own and outside mu; meanwhile the pass lists the last
// listing's sessions, cold, so their parses stand, and a session never
// listed is listed cold when Dim's own index of the user's inputs
// (timeline_events_users) has one of its. Nothing is read at all while
// the database's files are as they were (dimRevision).
//
// A body Dim rewrites in place without writing to its line (an image
// upgrade's or an externalization's migration) leaves its size counted as
// it was until the line is written to again: the size tells a session
// changed, and those rewrites change nothing a parse reads.

// dimInline is how many sequences a pass reads itself, under mu.
var dimInline int64 = 4096

// dimLine is a line of a session's.
type dimLine struct{ sid, branch string }

// dimSum is what rows add up to, as the listing tells a session changed:
// how many, their last sequences, their bytes, and the user's prompts.
type dimSum struct{ n, seq, size, prompts int64 }

func (s *dimSum) add(o dimSum, k int64) {
	s.n += k * o.n
	s.seq += k * o.seq
	s.size += k * o.size
	s.prompts += k * o.prompts
}

// dimTally is a line counted up to head: its rows' sum, and its last row
// (its sequence, tail, and its share of the sum, last).
type dimTally struct {
	head, tail int64
	last, sum  dimSum
}

// dimIdx is what Dim's lines add up to, for the database at path.
var dimIdx struct {
	sync.Mutex
	path  string
	lines map[dimLine]dimTally
	// gen drops what a read behind brings back after a Reset or another
	// database; behind is closed when the read behind ends
	gen    int
	behind chan struct{}
	// rev is the database's revision the last listing (dimLast) was made
	// at, "" for none to give again
	rev string
}

// dimRowsRead counts the rows of timeline_events the listing read, and
// dimBehindHook runs as a read behind starts; for the tests.
var (
	dimRowsRead   atomic.Int64
	dimBehindHook func()
)

// dimRevision is the database's revision (hermesRevision), "" while a
// write holds a rollback journal: a write under way is never kept.
func dimRevision(path string) string {
	if _, err := os.Stat(path + "-journal"); !os.IsNotExist(err) {
		return ""
	}
	return hermesRevision(path)
}

// dimUnchanged is the last listing again, on db, while the database's
// files are as they were when it was made.
func dimUnchanged(path, rev string, db *sql.DB) ([]file, bool) {
	dimIdx.Lock()
	same := rev != "" && dimIdx.path == path && dimIdx.rev == rev && dimIdx.behind == nil
	dimIdx.Unlock()
	if !same {
		return nil, false
	}
	dimLast.Lock()
	defer dimLast.Unlock()
	if dimLast.path != path {
		return nil, false
	}
	out := slices.Clone(dimLast.files)
	for i := range out {
		if ds := out[i].m().dim; ds != nil {
			d := *ds
			d.db = db // the scan's own handle: the last one's is closed
			out[i].w().dim = &d
		}
	}
	return out, true
}

// dimForget drops what was counted, and waits for a read behind to end.
func dimForget() {
	dimIdx.Lock()
	dimIdx.gen++
	dimIdx.path, dimIdx.lines, dimIdx.rev = "", nil, ""
	behind := dimIdx.behind
	dimIdx.Unlock()
	if behind != nil {
		<-behind
	}
	dimLast.Lock()
	dimLast.path, dimLast.files = "", nil
	dimLast.Unlock()
}

// dimForgetKept has the next pass read the database, as it is now.
func dimForgetKept() {
	dimIdx.Lock()
	dimIdx.rev = ""
	dimIdx.Unlock()
}

// dimMeta is what a pass reads of a session: who leads it, its title,
// folder, first words, model and times.
type dimMeta struct {
	leader, title, cwd, preview, model string
	created, up                        int64
}

func (m dimMeta) root(id string) string { return cmp.Or(m.leader, id) }

func dimMetas(tx *sql.Tx) (map[string]dimMeta, error) {
	rows, err := tx.Query(`SELECT s.session_id, COALESCE(s.leader_session_id, ''), COALESCE(s.created_at_ms, 0),
		COALESCE(m.title, ''), COALESCE(k.cwd, ''), COALESCE(k.preview, ''), COALESCE(k.updated_at_ms, 0),
		COALESCE(CASE WHEN COALESCE(s.leader_session_id, '') = '' AND json_valid(s.config) THEN json_extract(s.config, '$.model.modelId') END, '')
	FROM agent_sessions s
	LEFT JOIN session_metadata m ON m.session_id = s.session_id
	LEFT JOIN session_catalog k ON k.session_id = s.session_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]dimMeta{}
	for rows.Next() {
		var id string
		var m dimMeta
		if err := rows.Scan(&id, &m.leader, &m.created, &m.title, &m.cwd, &m.preview, &m.up, &m.model); err != nil {
			return nil, err
		}
		if id != "" {
			out[id] = m
		}
	}
	return out, rows.Err()
}

func dimHeads(tx *sql.Tx) (map[dimLine]int64, error) {
	rows, err := tx.Query(`SELECT session_id, branch_id, sequence FROM timeline_branches`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[dimLine]int64{}
	for rows.Next() {
		var l dimLine
		var head int64
		if err := rows.Scan(&l.sid, &l.branch, &head); err != nil {
			return nil, err
		}
		out[l] = head
	}
	return out, rows.Err()
}

// dimFrom is the sequence a line's rows are read from: its last row
// counted, or 0 to read it whole.
func dimFrom(t dimTally, ok bool, head int64) int64 {
	if !ok || t.tail == 0 || head < t.head {
		return 0
	}
	return t.tail
}

// dimCount reads a line's rows from where t left it to head.
func dimCount(tx *sql.Tx, l dimLine, t dimTally, ok bool, head int64) (dimTally, error) {
	from := dimFrom(t, ok, head)
	rows, err := tx.Query(`SELECT sequence, last_sequence, octet_length(body), `+dimPrompt+`
		FROM timeline_events e WHERE session_id = ?1 AND branch_id = ?2 AND sequence >= ?3 ORDER BY sequence`, l.sid, l.branch, from)
	if err != nil {
		return dimTally{}, err
	}
	defer rows.Close()
	n := dimTally{}
	if from > 0 {
		n = t
		n.sum.add(t.last, -1) // read again below
	}
	read := false
	for rows.Next() {
		var seq int64
		r := dimSum{n: 1}
		if err := rows.Scan(&seq, &r.seq, &r.size, &r.prompts); err != nil {
			return dimTally{}, err
		}
		if !read && from > 0 && seq != from {
			break // the last row counted is gone
		}
		read = true
		n.sum.add(r, 1)
		n.tail, n.last = seq, r
		dimRowsRead.Add(1)
	}
	if err := rows.Err(); err != nil {
		return dimTally{}, err
	}
	if from > 0 && !read {
		rows.Close()
		return dimCount(tx, l, dimTally{}, false, head)
	}
	n.head = head
	return n, nil
}

// dimList lists the sessions in the database at path, reading what its
// lines added since the last pass, and rev the database's revision read
// before it.
func dimList(db *sql.DB, path, rev string) ([]file, error) {
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	metas, err := dimMetas(tx)
	if err != nil {
		return nil, err
	}
	heads, err := dimHeads(tx)
	if err != nil {
		return nil, err
	}

	dimIdx.Lock()
	defer dimIdx.Unlock()
	if dimIdx.path != path || dimIdx.lines == nil {
		dimIdx.path, dimIdx.lines, dimIdx.rev = path, map[dimLine]dimTally{}, ""
		dimIdx.gen++
	}
	if dimIdx.behind == nil {
		var todo []dimLine
		var cost int64
		for l, head := range heads {
			t, ok := dimIdx.lines[l]
			if ok && t.head == head {
				continue
			}
			todo = append(todo, l)
			cost += head - dimFrom(t, ok, head) + 1
		}
		if cost > dimInline {
			dimReadBehind(path)
		} else {
			for _, l := range todo {
				t, ok := dimIdx.lines[l]
				n, err := dimCount(tx, l, t, ok, heads[l])
				if err != nil {
					return nil, err
				}
				dimIdx.lines[l] = n
			}
			for l := range dimIdx.lines {
				if _, ok := heads[l]; !ok {
					delete(dimIdx.lines, l) // a session Dim removed
				}
			}
		}
	}
	if dimIdx.behind != nil {
		dimIdx.rev = ""
		return dimListBehind(tx, db, path, metas)
	}

	type agg struct {
		all     dimSum
		prompts int64
		up      int64
	}
	roots := map[string]*agg{}
	at := func(id string) *agg {
		if roots[id] == nil {
			roots[id] = &agg{}
		}
		return roots[id]
	}
	for id, m := range metas {
		a := at(m.root(id))
		a.up = max(a.up, m.up)
	}
	for l, t := range dimIdx.lines {
		m, ok := metas[l.sid]
		if !ok {
			continue
		}
		root := m.root(l.sid)
		a := at(root)
		a.all.add(t.sum, 1)
		if root == l.sid {
			a.prompts += t.sum.prompts
		}
	}
	out := []file{}
	for id, a := range roots {
		m, ok := metas[id]
		if !ok || m.leader != "" || a.prompts == 0 {
			continue
		}
		f := dimFile(db, path, id, m)
		f.size = a.all.size
		f.mod = modOf(catpawTime(max(a.up, m.created)))
		f.w().rev = strings.Join([]string{strconv.FormatInt(a.all.n, 10), strconv.FormatInt(a.all.seq, 10),
			strconv.FormatInt(a.all.size, 10), strconv.FormatInt(a.up, 10), m.title, m.cwd}, "|")
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b file) int { return cmp.Compare(a.key, b.key) })
	dimIdx.rev = rev
	return out, nil
}

// dimFile is a session's file, but for what its rows add up to.
func dimFile(db *sql.DB, path, id string, m dimMeta) file {
	return file{
		agent:    "dim",
		key:      "dim:" + id,
		path:     path + "#" + url.QueryEscape(id),
		main:     true,
		mod:      modOf(catpawTime(max(m.up, m.created))),
		readOnly: true,
		more: &fileMore{
			sid: id,
			dim: &dimSession{db: db, title: m.title, cwd: m.cwd, preview: m.preview, model: m.model},
		},
	}
}

// dimListBehind is the listing while the lines are read behind: the last
// listing's sessions, and those Dim's own index of the user's inputs has
// one of, each cold.
func dimListBehind(tx *sql.Tx, db *sql.DB, path string, metas map[string]dimMeta) ([]file, error) {
	kept := map[string]file{}
	for _, f := range dimKept(path) {
		kept[f.m().sid] = f
	}
	asked := map[string]bool{}
	var index int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'timeline_events_users'`).Scan(&index); err != nil {
		return nil, err
	}
	if index > 0 {
		// one probe of the index a session; never the session's rows
		rows, err := tx.Query(`SELECT s.session_id FROM agent_sessions s WHERE COALESCE(s.leader_session_id, '') = ''
			AND EXISTS (SELECT 1 FROM timeline_events e INDEXED BY timeline_events_users
				WHERE e.session_id = s.session_id AND e.kind = 'input/message' AND json_type(e.body, '$.record.event.data.user') IS NOT NULL)`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			asked[id] = true
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	out := []file{}
	for id, m := range metas {
		if m.leader != "" {
			continue
		}
		f, ok := kept[id]
		if !ok {
			if !asked[id] {
				continue
			}
			f = dimFile(db, path, id, m)
			f.cold = true
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b file) int { return cmp.Compare(a.key, b.key) })
	return out, nil
}

// dimReadBehind starts reading the lines of the database at path that
// changed, on a connection of its own, outside mu; dimIdx is held.
func dimReadBehind(path string) {
	done := make(chan struct{})
	dimIdx.behind = done
	gen := dimIdx.gen
	base := make(map[dimLine]dimTally, len(dimIdx.lines))
	for l, t := range dimIdx.lines {
		base[l] = t
	}
	go func() {
		defer close(done)
		if h := dimBehindHook; h != nil {
			h()
		}
		lines, err := dimCountAll(path, base)
		dimIdx.Lock()
		defer dimIdx.Unlock()
		if dimIdx.behind == done {
			dimIdx.behind = nil
		}
		if err == nil && dimIdx.gen == gen {
			dimIdx.lines = lines
			dimIdx.rev = "" // the listing made meanwhile is not given again
		}
	}()
}

// dimCountAll reads every line of the database at path that changed
// since base, in a read transaction of its own.
func dimCountAll(path string, base map[dimLine]dimTally) (map[dimLine]dimTally, error) {
	db, err := provider.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	heads, err := dimHeads(tx)
	if err != nil {
		return nil, err
	}
	out := make(map[dimLine]dimTally, len(heads))
	for l, head := range heads {
		t, ok := base[l]
		if ok && t.head == head {
			out[l] = t
			continue
		}
		if out[l], err = dimCount(tx, l, t, ok, head); err != nil {
			return nil, err
		}
	}
	return out, nil
}
