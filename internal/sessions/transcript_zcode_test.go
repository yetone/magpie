package sessions

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// zcTranscriptDB makes a ZCode database with one session whose messages
// and parts were written in an order that is neither the rowid's nor the
// time's: the way a fork leaves them. A message's id is only in the row.
func zcTranscriptDB(t *testing.T) string {
	t.Helper()
	home := setupAgents(t)
	path := filepath.Join(home, ".zcode", "cli", "db", "db.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// ZCode orders a conversation by sequence; OpenCode's tables, which
	// the other tests build, have no such column, so add it here and let
	// zcodeOrderBy choose it: the reader's rowid fallback must not be
	// what these tests measure.
	for _, q := range []string{
		"ALTER TABLE message ADD COLUMN sequence integer",
		"ALTER TABLE part ADD COLUMN sequence integer",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	const sid = "ses_zcT"
	if _, err := db.Exec(`INSERT INTO session (id, project_id, slug, directory, title, version, time_created, time_updated) VALUES (?, 'p', 's', '/work/zc', 'A talk', '0.16.9', 1000, 4000)`, sid); err != nil {
		t.Fatal(err)
	}
	// Rowid order is A, B, C, D, E, F (insert order); time order is B, C, D,
	// A, E, F; the conversation's order, sequence, is B, C, A, D, E, F. A
	// reader that sorts by time or rowid shows the wrong one.
	zcMessage(t, db, sid, "msg_a", 4000, 3, "user", "real_user")
	zcMessage(t, db, sid, "msg_b", 1000, 1, "user", "real_user")
	zcMessage(t, db, sid, "msg_c", 2000, 2, "assistant", "")
	zcMessage(t, db, sid, "msg_d", 3000, 4, "user", "agent_runtime")
	// a reminder and a row with no origin at all: neither is a turn
	zcMessage(t, db, sid, "msg_e", 5000, 5, "user", "system_reminder")
	zcMessage(t, db, sid, "msg_f", 6000, 6, "user", "")
	// A's two parts are written in the order the rowid has (seq 2 then 1),
	// so the part order too is the sequence's, not the rowid's.
	zcPart(t, db, "msg_a", "prt_a1", 2000, 2, "golf hotel")
	zcPart(t, db, "msg_a", "prt_a2", 1000, 1, "echo foxtrot")
	zcPart(t, db, "msg_b", "prt_b", 0, 0, "alpha bravo")
	zcPart(t, db, "msg_c", "prt_c", 0, 0, "charlie delta")
	// A user row the agent filled itself, one marked synthetic as ZCode
	// does, and two more agent rows: the first, third and fourth fold as
	// context, the synthetic one the shared decoder drops whole.
	zcPart(t, db, "msg_d", "prt_d", 0, 0, "india juliet")
	zcSyntheticPart(t, db, "msg_d", "prt_d2", 0, 1, "kilo lima")
	zcPart(t, db, "msg_e", "prt_e", 0, 0, "mike november")
	zcPart(t, db, "msg_f", "prt_f", 0, 0, "november oscar")
	return home
}

func zcMessage(t *testing.T, db *sql.DB, sid, mid string, created, seq int64, role, origin string) {
	t.Helper()
	sem := ""
	if origin != "" {
		sem = `,"semantics":{"origin":"` + origin + `"}`
	}
	data := `{"role":"` + role + `","time":{"created":` + strconv.FormatInt(created, 10) + `}` + sem + `}`
	if _, err := db.Exec(`INSERT INTO message (id, session_id, time_created, time_updated, data, sequence) VALUES (?, ?, ?, ?, ?, ?)`, mid, sid, created, created, data, seq); err != nil {
		t.Fatal(err)
	}
}

func zcPart(t *testing.T, db *sql.DB, mid, pid string, created, seq int64, text string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data, sequence) VALUES (?, ?, 'ses_zcT', ?, ?, ?, ?)`,
		pid, mid, created, created, `{"type":"text","text":"`+text+`"}`, seq); err != nil {
		t.Fatal(err)
	}
}

func zcSyntheticPart(t *testing.T, db *sql.DB, mid, pid string, created, seq int64, text string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data, sequence) VALUES (?, ?, 'ses_zcT', ?, ?, ?, ?)`,
		pid, mid, created, created, `{"type":"text","synthetic":true,"text":"`+text+`"}`, seq); err != nil {
		t.Fatal(err)
	}
}

func zcTranscriptSession(t *testing.T) Session {
	t.Helper()
	zcTranscriptDB(t)
	return find(t, List(All), "zcode", "ses_zcT")
}

// zcTranscriptOrder is the conversation's text, in order, one part a line.
func zcTranscriptOrder(t *testing.T, s Session) []string {
	t.Helper()
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatalf("ZCode transcript: %v", err)
	}
	var out []string
	for _, p := range tr.Parts {
		out = append(out, p.Text)
	}
	return out
}

func TestTranscriptZCode(t *testing.T) {
	inZone(t, 0)
	s := zcTranscriptSession(t)
	got := zcTranscriptOrder(t, s)
	// the message ids are only in the rows, and the order is the
	// sequence's: by rowid it would start "golf hotel", by time "alpha"
	// then "charlie" then "india" then "golf". The agent's rows are folded
	// as context, and the synthetic one is gone whole.
	want := []string{"alpha bravo", "charlie delta", "echo foxtrot", "golf hotel", "india juliet", "mike november", "november oscar"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ZCode transcript = %q, want the conversation's order %q", got, want)
	}
	// a synthetic part is dropped whole, as OpenCode's are
	if strings.Contains(strings.Join(got, "|"), "kilo lima") {
		t.Fatalf("a synthetic part is shown: %q", got)
	}
	// the agent's notes in user rows are context, not something said: the
	// sheet shows them folded, search skips them, memdistill leaves them
	// out, and none is a turn
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatal(err)
	}
	folded := map[string]bool{}
	for _, p := range tr.Parts {
		if p.Kind == "context" {
			folded[p.Text] = true
		}
	}
	for _, note := range []string{"india juliet", "mike november", "november oscar"} {
		if !folded[note] {
			t.Fatalf("%q is not folded as context: %+v", note, tr.Parts)
		}
	}
	if hit, ok, err := SearchSession(context.Background(), s, NeedleOf("india")); err != nil || ok {
		t.Fatalf("search found the agent's note %v, %v; want it skipped", hit, err)
	}
	all, _, err := TurnsOf(s, math.MaxInt64)
	if err != nil {
		t.Fatal(err)
	}
	if all != 3 {
		t.Fatalf("turns = %d, want the 3 user text parts A and B hold, not the agent's notes", all)
	}
}

func TestZCodeTranscriptSearches(t *testing.T) {
	inZone(t, 0)
	// the helper the Cursor and Antigravity tests use: search finds each
	// word of each text part, so it reads ZCode's rows and not a file
	searchesEveryPart(t, zcTranscriptSession(t))
}

func TestZCodeTranscriptWithoutSequence(t *testing.T) {
	inZone(t, 0)
	// zcMakeDB builds OpenCode's tables, without sequence: an older
	// database gets the reader's rowid fallback, and still reads
	setupAgents(t)
	s := find(t, List(All), "zcode", "ses_zcA")
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatalf("ZCode transcript without sequence: %v", err)
	}
	if len(tr.Parts) == 0 {
		t.Fatal("a ZCode table without sequence reads nothing")
	}
}

func TestHasTranscriptZCode(t *testing.T) {
	if !HasTranscript("zcode") {
		t.Fatal("ZCode conversations must be readable as transcripts")
	}
}

func TestZCodeTranscriptSkipsBadRows(t *testing.T) {
	inZone(t, 0)
	home := zcTranscriptDB(t)
	zcWriteRows(t, filepath.Join(home, ".zcode", "cli", "db", "db.sqlite"),
		`INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES ('msg_bad', 'ses_zcT', 7000, 7000, '{not json')`,
		`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data) VALUES ('prt_bad', 'msg_b', 'ses_zcT', 0, 0, '{not json')`,
	)
	s := find(t, List(All), "zcode", "ses_zcT")
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatalf("a bad row closed the conversation: %v", err)
	}
	// the good parts are still there; the unparsable message has no role
	// to give parts, so it is left out
	text := partsText(tr)
	if !strings.Contains(text, "alpha bravo") || !strings.Contains(text, "echo foxtrot") {
		t.Fatalf("good parts lost after a bad row: %q", text)
	}
	// the parts layer is reused here too; make sure the bad part didn't
	// turn into something shown
	if strings.Contains(text, "not json") {
		t.Fatalf("a part that doesn't parse is shown: %q", text)
	}
}

func TestZCodeTranscriptSkipsOversizedPart(t *testing.T) {
	inZone(t, 0)
	home := zcTranscriptDB(t)
	// a tool output past zcodeMaxPart is read as nothing rather than
	// allocated whole: the 400,000 character budget is spent after
	// decoding, so the row is checked first
	big := strings.Repeat("x", zcodeMaxPart+1)
	zcWriteRows(t, filepath.Join(home, ".zcode", "cli", "db", "db.sqlite"),
		`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data) VALUES ('prt_big', 'msg_b', 'ses_zcT', 0, 0, '{"type":"text","text":"`+big+`"}')`,
	)
	s := find(t, List(All), "zcode", "ses_zcT")
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatalf("an oversized part closed the conversation: %v", err)
	}
	if got := len(partsText(tr)); got > 2*zcodeMaxPart {
		t.Fatalf("transcript is %d bytes, oversized part was kept", got)
	}
}

// TestZCodeFileOfDoesNotJoin guards the reason zcodeFileOf exists: the
// listing's join counts every message of every session, and took ~20s on a
// large database (zcode_titles.go). A transcript must not pay it, so with
// the message table out of the join's reach the store is still found.
func TestZCodeFileOfDoesNotJoin(t *testing.T) {
	inZone(t, 0)
	s := zcTranscriptSession(t)
	if s.Path == "" || !strings.Contains(s.Path, "#") {
		t.Fatalf("ZCode session path %q does not name its store", s.Path)
	}
	mu.Lock()
	closeDBs()
	mu.Unlock()
	zcWriteRows(t, zcodeDB(), `ALTER TABLE message RENAME TO message_moved`)
	mu.Lock()
	f, ok := zcodeFileOf(s)
	mu.Unlock()
	if !ok {
		t.Fatal("zcodeFileOf found no store for a listed session")
	}
	t.Cleanup(closeDBs) // the handle openDB kept, back before the temp dir goes
	if f.m().sid != s.ID {
		t.Fatalf("zcodeFileOf sid %q, want %q", f.m().sid, s.ID)
	}
	if _, ok := f.m().oc.(zcDB); !ok {
		t.Fatalf("zcodeFileOf store is %T, want zcDB", f.m().oc)
	}
}

// partsText is the conversation's words in order, for the tests above.
func partsText(t Transcript) string {
	var b strings.Builder
	for _, p := range t.Parts {
		b.WriteString(p.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// zcWriteRows runs qs on the ZCode database as the tests build it, with
// a writable handle: the reader opens its own read-only one.
func zcWriteRows(t *testing.T, path string, qs ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range qs {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// TestZCodeFileOfOnlyItsDB holds zcodeFileOf to ZCode's own database: a
// session whose path names another file is not opened, and one gone from
// the database has no transcript.
func TestZCodeFileOfOnlyItsDB(t *testing.T) {
	inZone(t, 0)
	s := zcTranscriptSession(t)
	other := filepath.Join(t.TempDir(), "other.sqlite")
	zcWriteRows(t, other, `CREATE TABLE session (id text)`, `INSERT INTO session VALUES ('ses_zcT')`)
	gone := s
	gone.ID, gone.Path = "ses_gone", zcodeDB()+"#ses_gone"
	elsewhere := s
	elsewhere.Path = other + "#" + s.ID
	t.Cleanup(closeDBs)
	for name, c := range map[string]Session{"elsewhere": elsewhere, "gone": gone} {
		mu.Lock()
		_, ok := zcodeFileOf(c)
		mu.Unlock()
		if ok {
			t.Fatalf("zcodeFileOf opened the %s session %q", name, c.Path)
		}
		if _, err := TranscriptOf(c); err != ErrNoTranscript {
			t.Fatalf("the %s session's transcript: %v, want ErrNoTranscript", name, err)
		}
	}
}
