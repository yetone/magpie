package sessions

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestDimScale measures Dim's listing over a large store: what a poll
// costs, how long it holds mu (the lock every agent's read takes), and
// how long another reader waits for mu while it runs. It runs only with
// MAGPIE_DIM_SCALE_HOME set, a folder of its own: the store is made
// there (rust/dimcode.sqlite) the first time, MAGPIE_DIM_SCALE_EVENTS
// rows (2,000,000 when not set), shaped as dimFixture's, and
// MAGPIE_DIM_SCALE_PASSES passes of each kind (5).
func TestDimScale(t *testing.T) {
	home := os.Getenv("MAGPIE_DIM_SCALE_HOME")
	if home == "" {
		t.Skip("MAGPIE_DIM_SCALE_HOME not set")
	}
	events, passes := 2_000_000, 5
	if n, err := strconv.Atoi(os.Getenv("MAGPIE_DIM_SCALE_EVENTS")); err == nil && n > 0 {
		events = n
	}
	if n, err := strconv.Atoi(os.Getenv("MAGPIE_DIM_SCALE_PASSES")); err == nil && n > 0 {
		passes = n
	}
	path := dimDBIn(home)
	if !fileExists(path) {
		start := time.Now()
		dimScaleStore(t, path, events)
		t.Logf("made %s in %v", path, time.Since(start).Round(time.Millisecond))
	}
	setup(t)
	t.Setenv("DIMCODE_HOME", home)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var rows, sessions int64
	db.QueryRow(`SELECT COUNT(*) FROM timeline_events`).Scan(&rows)
	db.QueryRow(`SELECT COUNT(*) FROM agent_sessions`).Scan(&sessions)
	info, _ := os.Stat(path)
	t.Logf("store: %d events, %d sessions, %d MB", rows, sessions, info.Size()>>20)

	// a pass of the Sessions page: List under mu, as each poll runs it
	timed := func() (pass, held time.Duration) {
		var wg sync.WaitGroup
		var waited time.Duration
		start := time.Now()
		wg.Add(1)
		go func() {
			defer wg.Done()
			List(0)
		}()
		// another agent's read, asking for mu once the pass has it
		time.Sleep(2 * time.Millisecond)
		w := time.Now()
		mu.Lock()
		waited = time.Since(w)
		mu.Unlock()
		wg.Wait()
		return time.Since(start), waited
	}
	settle := func() { dimWaitCatchUp() }

	began := time.Now()
	first, firstWait := timed()
	settle()
	firstDone := time.Since(began)
	t.Logf("first pass: %v, another reader waited %v (settled after %v)", first.Round(time.Millisecond), firstWait.Round(time.Millisecond), firstDone.Round(time.Millisecond))

	var same, sameWait, wrote, wroteWait []time.Duration
	for range passes {
		p, w := timed()
		same, sameWait = append(same, p), append(sameWait, w)
	}
	// Dim goes on writing one session while the page polls
	var active string
	db.QueryRow(`SELECT session_id FROM agent_sessions WHERE COALESCE(leader_session_id, '') = '' ORDER BY created_at_ms DESC LIMIT 1`).Scan(&active)
	for i := range passes {
		dimScaleAppend(t, db, active, 40, i)
		p, w := timed()
		settle()
		wrote, wroteWait = append(wrote, p), append(wroteWait, w)
	}
	med := func(d []time.Duration) time.Duration {
		d = slices.Clone(d)
		slices.Sort(d)
		return d[len(d)/2].Round(100 * time.Microsecond)
	}
	t.Logf("nothing written: pass %v, another reader waited %v (median of %d)", med(same), med(sameWait), len(same))
	t.Logf("40 events written to one session: pass %v, another reader waited %v (median of %d)", med(wrote), med(wroteWait), len(wrote))
}

// dimScaleAppend writes n events to sid's main line as Dim's daemon
// does: the rows, the line's head and the catalog's last activity.
func dimScaleAppend(t *testing.T, db *sql.DB, sid string, n, round int) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var head int64
	if err := tx.QueryRow(`SELECT sequence FROM timeline_branches WHERE session_id = ? AND branch_id = 'main'`, sid).Scan(&head); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UnixMilli()
	for i := range n {
		head++
		body := `{"encoding":"event","record":{"event":` + dimEvent(head, "step/tool-call", at+int64(i), `{"turn_id":"turn_live`+strconv.Itoa(round)+`","calls":[{"id":"call_live","name":"read_file","input":{"path":"main.go"}}]}`, "") + `,"refs":null,"trace":null,"batch_end":` + dimItoa(head) + `}}`
		if _, err := tx.Exec(`INSERT INTO timeline_events (session_id, branch_id, sequence, last_sequence, kind, body, event_id) VALUES (?, 'main', ?, ?, 'step/tool-call', ?, ?)`, sid, head, head, body, "evt_"+dimItoa(head)); err != nil {
			t.Fatal(err)
		}
	}
	tx.Exec(`UPDATE timeline_branches SET sequence = ? WHERE session_id = ? AND branch_id = 'main'`, head, sid)
	tx.Exec(`UPDATE session_catalog SET updated_at_ms = ? WHERE session_id = ?`, at+int64(n), sid)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// dimScaleStore makes a Dim store of about events rows at path: sessions
// of ~1,300 rows each (a few of 40,000), each turn a prompt, a model
// call, its thinking and text as output rows, tool calls with what they
// answered, and the usage.
func dimScaleStore(t *testing.T, path string, events int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range append([]string{"PRAGMA journal_mode=wal", "PRAGMA synchronous=off"}, dimSchema...) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec(`INSERT INTO agent_store_format (version) VALUES (53)`)
	result := strings.Repeat("func handler(w http.ResponseWriter, r *http.Request) { // line of a file the tool read\n", 12)
	written, s := 0, 0
	var tx *sql.Tx
	var ins *sql.Stmt
	for written < events {
		if s%50 == 0 {
			if tx != nil {
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			tx, _ = db.Begin()
			ins, _ = tx.Prepare(`INSERT INTO timeline_events (session_id, branch_id, sequence, last_sequence, kind, body, event_id) VALUES (?, 'main', ?, ?, ?, ?, ?)`)
		}
		id := fmt.Sprintf("ses_01JSCALE%018d", s)
		size := 1300
		if s%400 == 7 {
			size = 40_000
		}
		at := dimBase + int64(s)*600_000
		config := `{"model":{"providerId":"magpie","modelId":"claude-opus-5-5"},"cwd":"/Users/dev/work/p` + strconv.Itoa(s%40) + `","permissionMode":"default"}`
		tx.Exec(`INSERT INTO agent_sessions (session_id, config, created_at_ms, leader_session_id, origin) VALUES (?, ?, ?, NULL, 'client')`, id, config, at)
		tx.Exec(`INSERT INTO session_metadata (session_id, revision, title, title_source) VALUES (?, 1, ?, 'auto')`, id, "Task "+strconv.Itoa(s))
		var seq int64
		row := func(kind, body string, last int64) {
			if _, err := ins.Exec(id, seq, last, kind, body, nil); err != nil {
				t.Fatal(err)
			}
			written++
		}
		event := func(kind, data string) {
			seq++
			at += 50
			row(kind, `{"encoding":"event","record":{"event":`+dimEvent(seq, kind, at, data, "")+`,"refs":null,"trace":null,"batch_end":`+dimItoa(seq)+`}}`, seq)
		}
		output := func(kind, turn, req string) {
			first := seq + 1
			var recs []string
			for i := range 16 {
				seq++
				recs = append(recs, `{"event":`+dimEvent(seq, kind, at+int64(i)*10, `{"delta":"some words of the reply, `+strconv.Itoa(i)+` "}`, "")+`,"refs":null,"trace":null,"batch_end":`+dimItoa(seq)+`}`)
			}
			at += 200
			s := seq
			seq = first
			row(kind, `{"encoding":"output","turn_id":"`+turn+`","request_id":"`+req+`","started_at":`+dimItoa(at)+`,"records":[`+strings.Join(recs, ",")+`]}`, s)
			seq = s
		}
		for turn := 0; seq < int64(size); turn++ {
			tid := "turn_" + strconv.Itoa(turn)
			event("input/message", dimUser("Please look at the handler in file "+strconv.Itoa(turn)+" and fix it"))
			for k := 0; k < 6 && seq < int64(size); k++ {
				req := "req_" + strconv.Itoa(turn) + "_" + strconv.Itoa(k)
				event("model/call", dimCall(tid, req, "claude-opus-5-5"))
				output("step/thinking", tid, req)
				output("step/text", tid, req)
				event("step/tool-call", `{"turn_id":"`+tid+`","calls":[{"id":"call_`+req+`","name":"read_file","input":{"path":"handler.go"}}]}`)
				event("step/tool-completed", `{"turn_id":"`+tid+`","call_id":"call_`+req+`","result":{"content":[{"type":"text","text":`+strconv.Quote(result)+`}],"isError":false}}`)
				event("model/usage", dimUsage(tid, req, 12000, 300, 9000, 200))
			}
		}
		tx.Exec(`INSERT INTO timeline_branches (session_id, branch_id, info, sequence) VALUES (?, 'main', '{}', ?)`, id, seq)
		tx.Exec(`INSERT INTO session_catalog (session_id, updated_at_ms, preview, cwd) VALUES (?, ?, ?, ?)`, id, at, "Please look at the handler", "/Users/dev/work/p"+strconv.Itoa(s%40))
		s++
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
}
