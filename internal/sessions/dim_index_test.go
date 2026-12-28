package sessions

import (
	"database/sql"
	"fmt"
	"maps"
	"sync"
	"testing"
)

// dimWaitCatchUp waits for a read of Dim's lines behind to end.
func dimWaitCatchUp() {
	dimIdx.Lock()
	behind := dimIdx.behind
	dimIdx.Unlock()
	if behind != nil {
		<-behind
	}
}

// dimWhole is what adding up every event of the database at path, as
// the listing once did each pass, makes of each session: its size and
// rev.
func dimWhole(t *testing.T, path string) map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`WITH r AS (
		SELECT session_id AS id, COALESCE(NULLIF(leader_session_id, ''), session_id) AS root FROM agent_sessions),
	g AS (SELECT r.root, COUNT(*) AS n, SUM(e.last_sequence) AS seq, SUM(octet_length(e.body)) AS size,
			SUM(CASE WHEN r.id = r.root AND ` + dimPrompt + ` THEN 1 ELSE 0 END) AS prompts
		FROM timeline_events e JOIN r ON r.id = e.session_id GROUP BY r.root),
	c AS (SELECT r.root, MAX(c.updated_at_ms) AS up FROM session_catalog c JOIN r ON r.id = c.session_id GROUP BY r.root)
	SELECT s.session_id, g.n, g.seq, g.size, COALESCE(c.up, 0), COALESCE(m.title, ''), COALESCE(k.cwd, '')
	FROM g JOIN agent_sessions s ON s.session_id = g.root
	LEFT JOIN c ON c.root = g.root
	LEFT JOIN session_metadata m ON m.session_id = g.root
	LEFT JOIN session_catalog k ON k.session_id = g.root
	WHERE g.prompts > 0 AND COALESCE(s.leader_session_id, '') = ''`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, title, cwd string
		var n, seq, size, up int64
		if err := rows.Scan(&id, &n, &seq, &size, &up, &title, &cwd); err != nil {
			t.Fatal(err)
		}
		out[id] = fmt.Sprintf("%d %d|%d|%d|%d|%s|%s", size, n, seq, size, up, title, cwd)
	}
	return out
}

// dimIndexFiles gives direct calls to dimFiles the same database
// lifetime as a listing. An open reader keeps the fixture locked on Windows.
func dimIndexFiles() []file {
	mu.Lock()
	defer mu.Unlock()
	defer useDBs()()
	return dimFiles()
}

// dimListedRevs is the listing's size and rev of each session.
func dimListedRevs() map[string]string {
	out := map[string]string{}
	for _, f := range dimIndexFiles() {
		out[f.m().sid] = fmt.Sprintf("%d %s", f.size, f.m().rev)
	}
	return out
}

// A pass reads only the rows Dim wrote since the last one, and what it
// lists is what adding up every event would: a line written to, its last
// row grown in place, a new line, a member, a line gone back, a session
// removed (yyhhyyyyyy on X: every pass added up every event, seconds a
// pass under mu with millions of them).
func TestDimListReadsWhatChanged(t *testing.T) {
	setup(t)
	path, w := dimFixture(t, "wal")
	var all int64
	w.db.QueryRow(`SELECT COUNT(*) FROM timeline_events`).Scan(&all)
	same := func(step string, most int64) {
		t.Helper()
		dimRowsRead.Store(0)
		got := dimListedRevs()
		if read := dimRowsRead.Load(); read > most {
			t.Errorf("%s: %d rows read, want %d at most (%d in all)", step, read, most, all)
		}
		if want := dimWhole(t, path); !maps.Equal(got, want) {
			t.Errorf("%s: listed\n%v\nadding up every event:\n%v", step, got, want)
		}
	}
	same("first pass", all)
	same("nothing written", 0)

	// Dim writes on the shop's main line
	w.event(dimShop, "model/call", dimBase+100_000, dimCall("turn_3", "req_5", "claude-opus-5-5"))
	w.event(dimShop, "model/usage", dimBase+100_100, dimUsage("turn_3", "req_5", 10, 1, 0, 0))
	same("two events", 3)

	// its last row grown in place, as Dim runs a request's deltas on
	var seq int64
	var body string
	w.db.QueryRow(`SELECT sequence, body FROM timeline_events WHERE session_id = ? AND branch_id = 'main' ORDER BY sequence DESC LIMIT 1`, dimShop).Scan(&seq, &body)
	head := w.next(dimShop, "main")
	w.exec(`UPDATE timeline_events SET last_sequence = ?, body = ? WHERE session_id = ? AND branch_id = 'main' AND sequence = ?`, head, body+" ", dimShop, seq)
	same("the last row grown", 1)

	// a line of its own, and its member writes on
	w.exec(`INSERT INTO timeline_branches (session_id, branch_id, info, sequence) VALUES (?, 'br_two', '{}', 0)`, dimShop)
	w.eventOn(dimShop, "br_two", "input/message", dimBase+110_000, dimUser("另一条线"), "")
	w.event(dimMember, "step/tool-call", dimBase+110_100, `{"turn_id":"turn_m","calls":[{"id":"call_n","name":"read_file","input":{"path":"shop.go"}}]}`)
	same("a new line and a member", 3)

	// a session that was no session gets the user's prompt
	w.event(dimIdle, "input/message", dimBase+210_000, dimUser("你好"))
	same("a prompt in a session that had none", 2)
	if _, ok := dimListedRevs()[dimIdle]; !ok {
		t.Error("a session with a prompt now isn't listed")
	}

	// the fork's line goes back: its head below the one counted, its rows
	// past a sequence gone but the last (Dim's own code only drops a whole
	// session, branches first; this is a daemon that might, and the row
	// counted on last still being there must not hide it)
	var cut, last int64
	w.db.QueryRow(`SELECT MAX(sequence) FROM timeline_events WHERE session_id = ? AND kind = 'session/forked'`, dimFork).Scan(&cut)
	w.db.QueryRow(`SELECT MAX(sequence) FROM timeline_events WHERE session_id = ? AND branch_id = 'main'`, dimFork).Scan(&last)
	w.exec(`DELETE FROM timeline_events WHERE session_id = ? AND branch_id = 'main' AND sequence > ? AND sequence < ?`, dimFork, cut+1, last)
	w.exec(`UPDATE timeline_branches SET sequence = ? WHERE session_id = ? AND branch_id = 'main'`, cut+1, dimFork)
	same("a line gone back", cut+2)
	// then the row counted on last gone, the head moved on
	w.exec(`DELETE FROM timeline_events WHERE session_id = ? AND branch_id = 'main' AND sequence = ?`, dimFork, last)
	w.exec(`UPDATE timeline_branches SET sequence = ? WHERE session_id = ? AND branch_id = 'main'`, cut+2, dimFork)
	same("the row counted on last gone", cut+1)
	// and on the shop's line: the row counted on last gone with the one
	// before it, one written in their place, and one after
	var tail int64
	var kind string
	w.db.QueryRow(`SELECT sequence, kind, body FROM timeline_events WHERE session_id = ? AND branch_id = 'main' ORDER BY sequence DESC LIMIT 1`, dimShop).Scan(&tail, &kind, &body)
	w.exec(`DELETE FROM timeline_events WHERE session_id = ? AND branch_id = 'main' AND sequence >= ?`, dimShop, tail-1)
	w.exec(`INSERT INTO timeline_events (session_id, branch_id, sequence, last_sequence, kind, body) VALUES (?, 'main', ?, ?, ?, ?)`, dimShop, tail-1, tail+1, kind, body+"  ")
	w.exec(`INSERT INTO timeline_events (session_id, branch_id, sequence, last_sequence, kind, body) VALUES (?, 'main', ?, ?, ?, ?)`, dimShop, tail+2, tail+2, kind, body)
	w.exec(`UPDATE timeline_branches SET sequence = ? WHERE session_id = ? AND branch_id = 'main'`, tail+2, dimShop)
	var line int64
	w.db.QueryRow(`SELECT COUNT(*) FROM timeline_events WHERE session_id = ? AND branch_id = 'main'`, dimShop).Scan(&line)
	same("rows before the last counted rewritten", line)

	// Dim removes the idle session: its session first, its rows after
	w.exec(`DELETE FROM session_catalog WHERE session_id = ?`, dimIdle)
	w.exec(`DELETE FROM agent_sessions WHERE session_id = ?`, dimIdle)
	same("a session removed", 0)
	w.exec(`DELETE FROM timeline_events WHERE session_id = ?`, dimIdle)
	w.exec(`DELETE FROM timeline_branches WHERE session_id = ?`, dimIdle)
	same("its rows removed", 0)
}

// What would take a pass long to read (the first one over a large
// store) is read behind, outside mu, which every agent's read takes:
// meanwhile the pass lists what it listed last, and the sessions Dim's
// index has a prompt of, cold.
func TestDimReadsBehindOutsideMu(t *testing.T) {
	setup(t)
	path, w := dimFixture(t, "wal")
	keep := dimInline
	t.Cleanup(func() { dimInline, dimBehindHook = keep, nil })
	dimInline = 1
	started, release := make(chan struct{}), make(chan struct{})
	var first sync.Once
	dimBehindHook = func() {
		first.Do(func() { close(started) })
		<-release
	}
	var once sync.Once
	let := func() { once.Do(func() { close(release) }) }
	t.Cleanup(let)

	list := List(0)
	dimIdx.Lock()
	behind := dimIdx.behind != nil
	dimIdx.Unlock()
	if !behind {
		t.Fatal("a first pass over more than dimInline sequences read them itself, under mu")
	}
	<-started
	// the read behind is under way, and holds nothing another read needs
	if !mu.TryLock() {
		t.Fatal("mu held while Dim's lines are read")
	}
	mu.Unlock()
	for _, s := range list {
		if s.Agent == "dim" {
			t.Errorf("a session with no parse yet listed while its lines are read: %+v", s)
		}
	}
	fs := dimIndexFiles()
	if len(fs) != 2 {
		t.Errorf("listed while read behind: %+v, want the two with a prompt, cold", fs)
	}
	for _, f := range fs {
		if !f.cold {
			t.Errorf("not cold while read behind: %+v", f)
		}
	}

	let()
	dimWaitCatchUp()
	if got, want := dimListedRevs(), dimWhole(t, path); !maps.Equal(got, want) {
		t.Errorf("after the read behind: %v, want %v", got, want)
	}
	dimListed(t, List(0), dimShop)

	// a little written is read in the pass
	dimInline = 4096
	dimRowsRead.Store(0)
	w.event(dimFork, "input/message", dimBase+130_000, dimUser("再试一次"))
	if got, want := dimListedRevs(), dimWhole(t, path); !maps.Equal(got, want) || dimRowsRead.Load() != 2 {
		t.Errorf("after a write: %v, want %v (%d rows read)", got, want, dimRowsRead.Load())
	}
}
