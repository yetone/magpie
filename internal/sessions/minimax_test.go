package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zyh6036 on X: with MiniMax Code Desktop connected, neither the agent
// nor its sessions showed in magpie's statistics. testdata/minimax-compacted
// is what @minimax-ai/code 0.8.8 (the runtime the desktop app runs too)
// wrote in a sandbox against a fake upstream, paths made /Users/me/sb: two
// sessions of two turns each, one through magpie's own entry
// (custom_provider:magpie), one through a relay, each compacted before its
// second turn, so the first turn and the second prompt are only in
// snapshots/g000000000000--….jsonl and messages.jsonl starts at the summary.
const (
	mcodeMagpie = "mvs_3868aaa2dadc41d9b20b948cdc22fae4"
	mcodeRelay  = "mvs_779ef98f59d14f6b845e467a32f98cd9"
)

// mcodeDB writes the runtime's database as the app makes it (the table's
// CREATE as sqlite_master has it, the sandbox's rows' values).
func mcodeDB(t *testing.T, dir string, rows [][3]string) string {
	t.Helper()
	p := filepath.Join(dir, "v2", "sqlite", "runtime-state.sqlite")
	os.MkdirAll(filepath.Dir(p), 0o755)
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE local_runtime_sessions (session_id TEXT PRIMARY KEY, record_json TEXT NOT NULL, updated_at_ms INTEGER NOT NULL, "columnar_version" INTEGER NOT NULL DEFAULT 0, "agent_name" TEXT, "runtime" TEXT, "session_type" TEXT, "status" TEXT, "archived" INTEGER NOT NULL DEFAULT 0, "visibility" TEXT NOT NULL DEFAULT 'visible', "session_kind" TEXT NOT NULL DEFAULT 'unknown' CHECK (session_kind IN ('conversation','task','peek','channel','cron','unknown')), "purpose" TEXT, "purpose_kind" TEXT NOT NULL DEFAULT '', "origin_cron_id" TEXT, "parent_session_id" TEXT, "workspace_dir" TEXT, "project_workspace_dir" TEXT, "is_default_workspace" INTEGER NOT NULL DEFAULT 0 CHECK (is_default_workspace IN (0,1)), "title" TEXT, "created_at_ms" INTEGER, "error_message" TEXT, "error_code" INTEGER, "extra_data_json" TEXT NOT NULL DEFAULT '{}', "project_id" INTEGER, history_relative_dir TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO local_runtime_sessions (session_id, record_json, updated_at_ms, agent_name, runtime, session_type, session_kind, workspace_dir, title, created_at_ms) VALUES (?, '{}', 1796982532662, 'mavis', 'pi-agent', 'branch', 'conversation', ?, ?, 1796982145902)`, r[0], r[1], r[2]); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestMiniMaxCodeSessions(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	dir := filepath.Join(filepath.Dir(claude), "home", ".minimax")
	copyTree(t, "testdata/minimax-compacted", dir)
	mcodeDB(t, dir, [][3]string{
		{mcodeMagpie, "/Users/me/sb/work", "Greet me"},
		{mcodeRelay, "/Users/me/sb/work", "Say hi again."},
	})
	ss := List(0)
	if n := count(ss, "minimax-code"); n != 2 {
		t.Fatalf("want MiniMax Code's 2 sessions, got %d", n)
	}
	want := Tokens{Input: 246, Output: 14, CacheRead: 100, CacheWrite: 40}
	m := find(t, ss, "minimax-code", mcodeMagpie)
	// both turns: the first from the snapshot, the second after the
	// compaction; the calls through magpie's entry are the session's own
	if m.Tokens != want || model(m, "m2").Tokens != want {
		t.Fatalf("magpie entry: %+v %+v", m.Tokens, m.Models)
	}
	// the name and folder from the runtime's database
	if m.Title != "Greet me" || m.Cwd != "/Users/me/sb/work" {
		t.Fatalf("magpie entry: title %q cwd %q", m.Title, m.Cwd)
	}
	if !m.Start.Equal(time.UnixMilli(1796982146193)) || !m.Last.Equal(time.UnixMilli(1796982532662)) {
		t.Fatalf("magpie entry times %s %s", m.Start, m.Last)
	}
	r := find(t, ss, "minimax-code", mcodeRelay)
	if r.Tokens != want || model(r, "r1").Tokens != want || r.Title != "Say hi again." {
		t.Fatalf("relay: %+v %+v %q", r.Tokens, r.Models, r.Title)
	}
}

// The prompts and replies of both turns, the first prompt the title when
// the database has no row, the typed text only (canonicalTextRange), not
// the system reminder before it.
func TestMiniMaxCodeCounts(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	dir := filepath.Join(filepath.Dir(claude), "home", ".minimax")
	copyTree(t, "testdata/minimax-compacted", dir)
	fs := minimaxFilesIn(filepath.Join(dir, "v2", "sessions"))
	if len(fs) != 2 {
		t.Fatalf("files %+v", fs)
	}
	for _, f := range fs {
		if f.key != "minimax-code:"+mcodeMagpie {
			continue
		}
		s := parseMiniMax(f)
		d := s.Days.of("2026-12-11")
		if d == nil || d.Prompts != 2 || d.Replies != 2 {
			t.Fatalf("day %+v", d)
		}
		if s.Title != "Say hello in one word." || s.Cwd != "" {
			t.Fatalf("title %q cwd %q", s.Title, s.Cwd)
		}
		return
	}
	t.Fatal("no session through magpie's entry")
}

// A compaction adds a snapshot and rewrites messages.jsonl: the listing's
// size and time take the snapshots in, so the session is read again.
func TestMiniMaxCodeSnapshotsReread(t *testing.T) {
	claude, _ := setup(t)
	dir := filepath.Join(filepath.Dir(claude), "home", ".minimax")
	copyTree(t, "testdata/minimax-compacted", dir)
	sessions := filepath.Join(dir, "v2", "sessions")
	before := minimaxFilesIn(sessions)
	snap, _ := filepath.Glob(filepath.Join(sessions, "*", "*", "*", "*", "snapshots", "g*.jsonl"))
	if len(snap) != 2 {
		t.Fatalf("snapshots %v", snap)
	}
	b, _ := os.ReadFile(snap[0])
	next := filepath.Join(filepath.Dir(snap[0]), "g000000000001--ctx_next.jsonl")
	if err := os.WriteFile(next, b, 0o644); err != nil {
		t.Fatal(err)
	}
	after := minimaxFilesIn(sessions)
	grew := 0
	for i := range after {
		if after[i].size != before[i].size {
			grew++
		}
	}
	if grew != 1 {
		t.Fatalf("a new snapshot changed %d sessions' size", grew)
	}
}

// The Sessions page's consent: MiniMax Code's folder unread, none listed.
func TestMiniMaxCodeSessionsNeedConsent(t *testing.T) {
	claude, _ := setup(t)
	dir := filepath.Join(filepath.Dir(claude), "home", ".minimax")
	copyTree(t, "testdata/minimax-compacted", dir)
	if fs := minimaxFilesIn(filepath.Join(dir, "v2", "sessions")); len(fs) != 2 {
		t.Fatalf("with consent: %d", len(fs))
	}
	if err := SetReads(nil, map[string]bool{"minimax-code": false}); err != nil {
		t.Fatal(err)
	}
	if fs := minimaxFilesIn(filepath.Join(dir, "v2", "sessions")); len(fs) != 0 {
		t.Fatalf("without consent: %d", len(fs))
	}
	for _, s := range List(0) {
		if s.Agent == "minimax-code" {
			t.Fatalf("listed without consent: %+v", s)
		}
	}
}

// The conversation reads as the counts do: both turns, the first from the
// snapshot, each prompt as typed, the compaction's summary as context, the
// runtime's hidden session-identity reminder left out, so memory learning
// and the Sessions page read MiniMax Code's sessions too.
func TestMiniMaxCodeTranscript(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	dir := filepath.Join(filepath.Dir(claude), "home", ".minimax")
	copyTree(t, "testdata/minimax-compacted", dir)
	s := find(t, List(0), "minimax-code", mcodeMagpie)
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range tr.Parts {
		got = append(got, p.Role+"/"+p.Kind)
		if p.Kind != "context" && (strings.Contains(p.Text, "<system-reminder>") || strings.Contains(p.Text, "sessionId:")) {
			t.Fatalf("a reminder shown: %+v", p)
		}
		if p.Role == "assistant" && p.Model != "m2" {
			t.Fatalf("reply's model %q", p.Model)
		}
	}
	want := "user/text assistant/text user/text user/context assistant/text"
	if strings.Join(got, " ") != want || tr.Parts[0].Text != "Say hello in one word." || !strings.HasPrefix(tr.Parts[3].Text, "Hello from the fake upstream 2.") {
		t.Fatalf("parts %v\n%+v", got, tr.Parts)
	}
}
