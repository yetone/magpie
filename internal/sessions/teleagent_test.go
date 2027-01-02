package sessions

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func teleAgentDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, query := range []string{
		`PRAGMA journal_mode=WAL`,
		`CREATE TABLE session (id TEXT PRIMARY KEY, parent_id TEXT, directory TEXT, title TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL)`,
		`CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
		`CREATE TABLE part (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, session_id TEXT NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func teleAgentFixture(t *testing.T, data, account string) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(data, "TeleAgent", "users", account, "teleagent.db")
	return path, teleAgentDB(t, path)
}

func teleAgentSession(t *testing.T, db *sql.DB, sid, parent, directory, title string, created, updated int64) {
	t.Helper()
	var p, d, name any
	if parent != "" {
		p = parent
	}
	if directory != "" {
		d = directory
	}
	if title != "" {
		name = title
	}
	if _, err := db.Exec(`INSERT INTO session VALUES (?, ?, ?, ?, ?, ?)`, sid, p, d, name, created, updated); err != nil {
		t.Fatal(err)
	}
}

func teleAgentPart(t *testing.T, db *sql.DB, sid, mid, pid string, created int64, data string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO part VALUES (?, ?, ?, ?, ?, ?)`, pid, mid, sid, created, created, data); err != nil {
		t.Fatal(err)
	}
}

func teleAgentSessionByID(t *testing.T, id string) Session {
	t.Helper()
	for _, s := range List(All) {
		if s.Agent == "teleagent" && s.ID == id {
			return s
		}
	}
	t.Fatalf("TeleAgent session %q not found", id)
	return Session{}
}

// Two accounts may use the same raw session id without sharing rows, parents,
// public ids or transcripts. Message and part data deliberately has no id:
// the message id column is what joins the parts.
func TestTeleAgentAccountsTranscriptAndSearch(t *testing.T) {
	claude, _ := setup(t)
	data := filepath.Join(filepath.Dir(claude), "data")
	const (
		sid = "ses/shared 1"
		t0  = int64(1790400000000)
	)
	pathA, dbA := teleAgentFixture(t, data, "account-a")
	pathB, dbB := teleAgentFixture(t, data, "account-b")
	pathA = canonicalHermesPath(pathA)
	pathB = canonicalHermesPath(pathB)

	// NULL title and directory exercise TeleAgent's COALESCE info query. The
	// title comes from the first user part and cwd from the assistant's path.
	teleAgentSession(t, dbA, sid, "", "", "", t0, t0)
	ocInsert(t, dbA, sid, "m1", t0+1000, t0+1000,
		`{"role":"user","time":{"created":1790400001000}}`)
	teleAgentPart(t, dbA, sid, "m1", "p1", t0+1000, `{"type":"text","text":"alpha unique needle"}`)
	ocInsert(t, dbA, sid, "m2", t0+2000, t0+3000,
		`{"role":"assistant","modelID":"model-a","providerID":"provider-a","path":{"cwd":"/work/a","root":"/work"},"time":{"created":1790400002000,"completed":1790400003000},"tokens":{"input":10,"output":4,"reasoning":2,"total":16,"cache":{"read":3,"write":1}}}`)
	teleAgentPart(t, dbA, sid, "m2", "p2", t0+2000, `{"type":"reasoning","text":"think alpha"}`)
	teleAgentPart(t, dbA, sid, "m2", "p3", t0+2001, `{"type":"text","text":"alpha answer"}`)
	teleAgentPart(t, dbA, sid, "m2", "p4", t0+2002, `{"type":"tool","tool":"shell","state":{"input":{"cmd":"pwd"},"output":"/work/a"}}`)
	teleAgentSession(t, dbA, "child-a", sid, "", "", t0+4000, t0+4000)
	ocInsert(t, dbA, "child-a", "m3", t0+4000, t0+4000,
		`{"role":"assistant","modelID":"model-a","time":{"created":1790400004000,"completed":1790400004000},"tokens":{"input":5,"output":1,"reasoning":0,"cache":{"read":0,"write":0}}}`)

	teleAgentSession(t, dbB, sid, "", "/work/b", "Beta account", t0, t0)
	ocInsert(t, dbB, sid, "m1", t0+1000, t0+1000,
		`{"role":"user","time":{"created":1790400001000}}`)
	teleAgentPart(t, dbB, sid, "m1", "p1", t0+1000, `{"type":"text","text":"beta words"}`)
	ocInsert(t, dbB, sid, "m2", t0+2000, t0+2000,
		`{"role":"assistant","modelID":"model-b","time":{"created":1790400002000,"completed":1790400002000},"tokens":{"input":20,"output":2,"reasoning":0,"cache":{"read":0,"write":0}}}`)
	teleAgentPart(t, dbB, sid, "m2", "p2", t0+2000, `{"type":"text","text":"beta answer"}`)

	listed := List(All)
	var got []Session
	for _, s := range listed {
		if s.Agent == "teleagent" {
			got = append(got, s)
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %d TeleAgent roots, want one per account: %+v", len(got), got)
	}
	a := find(t, got, "teleagent", teleAgentID(pathA, sid))
	b := find(t, got, "teleagent", teleAgentID(pathB, sid))
	if a.ID == b.ID {
		t.Fatalf("two accounts have the same public id %q", a.ID)
	}
	if a.Path != pathA+"#"+url.QueryEscape(sid) || b.Path != pathB+"#"+url.QueryEscape(sid) {
		t.Errorf("escaped account paths:\nA %q\nB %q", a.Path, b.Path)
	}
	if a.Title != "alpha unique needle" || a.Cwd != "/work/a" || b.Title != "Beta account" || b.Cwd != "/work/b" {
		t.Errorf("account metadata crossed or missing:\nA %+v\nB %+v", a, b)
	}
	if !a.ReadOnly || !b.ReadOnly || a.Resume != "" || b.Resume != "" || !a.Transcript || !b.Transcript {
		t.Errorf("read-only/transcript state:\nA %+v\nB %+v", a, b)
	}
	if m := model(a, "model-a"); m.Tokens != (Tokens{Input: 15, Output: 7, CacheRead: 3, CacheWrite: 1}) {
		t.Errorf("root and child usage = %+v", m.Tokens)
	}
	if m := model(b, "model-b"); m.Tokens != (Tokens{Input: 20, Output: 2}) {
		t.Errorf("second account usage = %+v", m.Tokens)
	}
	for _, managed := range ListAgent("teleagent") {
		if managed.Deletable || managed.Resume != "" {
			t.Errorf("mutation or resume exposed: %+v", managed)
		}
	}

	tr, err := TranscriptOf(a)
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{Role: "user", Kind: "text", Text: "alpha unique needle"},
		{Role: "assistant", Kind: "thinking", Text: "think alpha", Model: "model-a"},
		{Role: "assistant", Kind: "text", Text: "alpha answer", Model: "model-a"},
		{Role: "assistant", Kind: "tool_use", Name: "shell", Text: `{"cmd":"pwd"}`, Model: "model-a"},
		{Role: "tool", Kind: "tool_result", Name: "shell", Text: "/work/a"},
	}
	if !reflect.DeepEqual(tr.Parts, want) {
		t.Errorf("transcript:\n got %#v\nwant %#v", tr.Parts, want)
	}
	other, err := TranscriptOf(b)
	if err != nil || len(other.Parts) != 2 || other.Parts[0].Text != "beta words" || other.Parts[1].Text != "beta answer" {
		t.Errorf("second account transcript = %+v, %v", other.Parts, err)
	}
	if hit, ok, err := SearchSession(context.Background(), a, NeedleOf("alpha unique")); err != nil || !ok || hit.Role != "user" || hit.Kind != "text" {
		t.Errorf("SearchSession alpha = %+v, %v, %v", hit, ok, err)
	}
	if _, ok, err := SearchSession(context.Background(), b, NeedleOf("alpha unique")); err != nil || ok {
		t.Errorf("alpha found in second account: %v, %v", ok, err)
	}

	// The same path in the other account is not enough: its public id must
	// match too. An arbitrary existing SQLite path is never opened.
	wrong := a
	wrong.Path = b.Path
	if _, err := TranscriptOf(wrong); !errors.Is(err, ErrNoTranscript) {
		t.Errorf("cross-account forged path: %v", err)
	}
	outsidePath := filepath.Join(t.TempDir(), "outside.db")
	outsideDB := teleAgentDB(t, outsidePath)
	outsidePath = canonicalHermesPath(outsidePath)
	teleAgentSession(t, outsideDB, sid, "", "/outside", "Outside", t0, t0)
	ocInsert(t, outsideDB, sid, "m1", t0+1000, t0+1000, `{"role":"user","time":{"created":1790400001000}}`)
	teleAgentPart(t, outsideDB, sid, "m1", "p1", t0+1000, `{"type":"text","text":"outside secret"}`)
	oldOpen := teleAgentOpenDB
	var opened []string
	teleAgentOpenDB = func(path string) *sql.DB {
		opened = append(opened, path)
		return oldOpen(path)
	}
	t.Cleanup(func() { teleAgentOpenDB = oldOpen })
	forged := a
	forged.Path = outsidePath + "#" + url.QueryEscape(sid)
	if _, err := TranscriptOf(forged); !errors.Is(err, ErrNoTranscript) {
		t.Errorf("outside forged path: %v", err)
	}
	if slices.Contains(opened, outsidePath) {
		t.Fatalf("caller-selected database was opened: %q", opened)
	}
}

// A WAL-only, same-length session rewrite with unchanged row times is still a
// change. The database revision refreshes fingerprints, and only that session
// is parsed again.
func TestTeleAgentWALRewriteParsesOnlyItsSession(t *testing.T) {
	claude, _ := setup(t)
	data := filepath.Join(filepath.Dir(claude), "data")
	path, db := teleAgentFixture(t, data, "account")
	path = canonicalHermesPath(path)
	const t0 = int64(1790400000000)
	for i, sid := range []string{"idle1", "idle2", "busy"} {
		teleAgentSession(t, db, sid, "", "/work", "busy-one", t0, t0)
		created := t0 + int64(i+1)*1000
		ocInsert(t, db, sid, "m-"+sid, created, created,
			`{"role":"user","time":{"created":1790400001000}}`)
		teleAgentPart(t, db, sid, "m-"+sid, "p-"+sid, created, `{"type":"text","text":"first words"}`)
	}
	var parsed atomic.Int32
	parseHook = func() { parsed.Add(1) }
	t.Cleanup(func() { parseHook = nil })
	List(All)
	parsed.Store(0)
	List(All)
	if n := parsed.Load(); n != 0 {
		t.Fatalf("unchanged store parsed %d sessions", n)
	}
	oldInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE session SET title = 'busy-two' WHERE id = 'busy'`); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, oldInfo.ModTime(), oldInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	updated := teleAgentSessionByID(t, teleAgentID(path, "busy"))
	if updated.Title != "busy-two" {
		t.Errorf("WAL rewrite not read: title %q", updated.Title)
	}
	if n := parsed.Load(); n != 1 {
		t.Errorf("one WAL rewrite parsed %d sessions, want 1", n)
	}
	Reset()
	teleAgentPrinted.Lock()
	left := len(teleAgentPrinted.stores)
	teleAgentPrinted.Unlock()
	if left != 0 {
		t.Errorf("Reset left %d TeleAgent fingerprint stores", left)
	}
}

// Discovery is metadata-only. With the ordinary fresh-install permission gate
// closed, even a listed TeleAgent database is not opened; enabling just that
// agent makes list/search/show available read-only.
func TestTeleAgentPermissionClosedOpensNoDatabase(t *testing.T) {
	d := consentHome(t)
	data := filepath.Join(filepath.Dir(d.claude), "data")
	const (
		sid = "ses_private"
		t0  = int64(1790400000000)
	)
	path, db := teleAgentFixture(t, data, "private")
	path = canonicalHermesPath(path)
	teleAgentSession(t, db, sid, "", "/private", "Private", t0, t0)
	ocInsert(t, db, sid, "m1", t0+1000, t0+1000, `{"role":"user","time":{"created":1790400001000}}`)
	teleAgentPart(t, db, sid, "m1", "p1", t0+1000, `{"type":"text","text":"private words"}`)
	oldOpen := teleAgentOpenDB
	var opened atomic.Int32
	teleAgentOpenDB = func(path string) *sql.DB {
		opened.Add(1)
		return oldOpen(path)
	}
	t.Cleanup(func() { teleAgentOpenDB = oldOpen })
	if Reads("teleagent") {
		t.Fatal("fresh install reads TeleAgent by default")
	}
	if !slices.Contains(Found(), "teleagent") {
		t.Error("Found does not register the discovered TeleAgent store")
	}
	if dirs := Dirs(); !slices.Contains(dirs, filepath.Dir(path)) {
		t.Errorf("Dirs does not name the account store: %v", dirs)
	}
	for _, s := range List(All) {
		if s.Agent == "teleagent" {
			t.Errorf("permission-closed listing includes %+v", s)
		}
	}
	s := Session{Agent: "teleagent", ID: teleAgentID(path, sid), Path: path + "#" + url.QueryEscape(sid)}
	if _, err := TranscriptOf(s); !errors.Is(err, ErrNotRead) {
		t.Errorf("permission-closed transcript: %v", err)
	}
	if _, _, err := SearchSession(context.Background(), s, NeedleOf("private")); !errors.Is(err, ErrNotRead) {
		t.Errorf("permission-closed search: %v", err)
	}
	if n := opened.Load(); n != 0 {
		t.Fatalf("permission-closed discovery/read opened TeleAgent %d times", n)
	}
	if err := SetReads(new(bool), map[string]bool{"teleagent": true}); err != nil {
		t.Fatal(err)
	}
	got := teleAgentSessionByID(t, s.ID)
	if !got.ReadOnly || got.Resume != "" || opened.Load() == 0 {
		t.Errorf("enabled read-only session = %+v, opens %d", got, opened.Load())
	}
	hit, ok, err := SearchSession(context.Background(), got, NeedleOf("private words"))
	if err != nil || !ok || !strings.Contains(hit.Match, "private") {
		t.Errorf("enabled search = %+v, %v, %v", hit, ok, err)
	}
}

func TestTeleAgentSearchIndexSeesWALRewrite(t *testing.T) {
	claude, _ := setup(t)
	data := filepath.Join(filepath.Dir(claude), "data")
	path, db := teleAgentFixture(t, data, "account")
	const t0 = int64(1790400000000)
	teleAgentSession(t, db, "sid", "", "/work", "Search rewrite", t0, t0)
	ocInsert(t, db, "sid", "m1", t0+1000, t0+1000, `{"role":"user","time":{"created":1790400001000}}`)
	teleAgentPart(t, db, "sid", "m1", "p1", t0+1000, `{"type":"text","text":"oldneedle"}`)
	ctx := context.Background()
	if err := SaidReady(ctx, 5*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	found, err := SearchSaid(ctx, NeedleOf("oldneedle"), "teleagent", "", 10)
	if err != nil || len(found.Hits) != 1 {
		t.Fatalf("initial search index = %+v, %v", found, err)
	}
	oldInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE part SET data = '{"type":"text","text":"newneedle"}', time_updated = time_updated + 1 WHERE id = 'p1'`); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, oldInfo.ModTime(), oldInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	// Avoid the index's ordinary freshness interval without waiting on wall
	// time: the first refresh above has already finished.
	saidIdx.mu.Lock()
	saidIdx.at = time.Time{}
	saidIdx.mu.Unlock()
	if err := SaidReady(ctx, 5*time.Second, nil); err != nil {
		t.Fatal(err)
	}
	found, err = SearchSaid(ctx, NeedleOf("newneedle"), "teleagent", "", 10)
	if err != nil || len(found.Hits) != 1 {
		t.Fatalf("WAL rewrite was not indexed = %+v, %v", found, err)
	}
	found, err = SearchSaid(ctx, NeedleOf("oldneedle"), "teleagent", "", 10)
	if err != nil || len(found.Hits) != 0 {
		t.Fatalf("stale text remained indexed = %+v, %v", found, err)
	}
}
