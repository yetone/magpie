package sessions

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// xiaoguoba962464 on X: with the Codex app on magpie, part of the older
// history was gone. Codex before 0.4x wrote a session_meta that names no
// provider at all (testdata/codex-0.45-noprovider.jsonl is codex 0.45.0's
// own, from a sandbox run), and Codex's backfill gave its row the
// provider Codex was on then. Codex reads such a file as on the provider
// it is on now, so the row is all that keeps it on OpenAI, and the moves
// left it there: RelabelCodexThreads found no provider to write over, and
// MoveRecentCodexThreads read the file as OpenAI's, not the relay's its
// row names. Each moves its row now, the file left as it was.
func TestCodexThreadsNamingNoProviderMoveByRow(t *testing.T) {
	_, home := manageSetup(t)
	fixture, err := os.ReadFile(filepath.Join("testdata", "codex-0.45-noprovider.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	const realID = "01a2498d-4aea-7240-a68f-20c6d636c03f"
	if bytes.Contains(bytes.SplitN(fixture, []byte("\n"), 2)[0], []byte("model_provider")) {
		t.Fatal("the fixture names a provider")
	}
	head, rest, _ := bytes.Cut(fixture, []byte("\n"))
	// the same thread with "model_provider": null and "", as an
	// Option<String> without skip_serializing_if writes None
	variant := func(id string, kv string) []byte {
		h := bytes.Replace(head, []byte(realID), []byte(id), 1)
		if kv != "" {
			h = bytes.Replace(h, []byte(`"source":"exec"`), []byte(`"source":"exec",`+kv), 1)
		}
		return append(append(h, '\n'), bytes.ReplaceAll(rest, []byte(realID), []byte(id))...)
	}
	const (
		none  = realID
		null  = "01a2498d-4aea-7240-a68f-20c6d636c0a1"
		empty = "01a2498d-4aea-7240-a68f-20c6d636c0a2"
		relay = "01a2498d-4aea-7240-a68f-20c6d636c0a3"
	)
	day := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	dir := filepath.Join(home, "sessions", "2026", "12", "06")
	os.MkdirAll(dir, 0o755)
	paths := map[string]string{}
	bodies := map[string][]byte{}
	for id, kv := range map[string]string{none: "", null: `"model_provider":null`, empty: `"model_provider":""`, relay: ""} {
		paths[id] = filepath.Join(dir, "rollout-2026-12-06T12-12-06-"+id+".jsonl")
		bodies[id] = variant(id, kv)
		if err := os.WriteFile(paths[id], bodies[id], 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(paths[id], day, day)
	}
	db := filepath.Join(home, "state_5.sqlite")
	d, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, rollout_path TEXT NOT NULL, model_provider TEXT NOT NULL, title TEXT NOT NULL, archived INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for id := range paths {
		p := "openai"
		if id == relay {
			p = "myrelay"
		}
		if _, err := d.Exec(`INSERT INTO threads VALUES (?, ?, ?, 't', 0, ?)`, id, paths[id], p, day.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	d.Close()

	moved, err := RelabelCodexThreads(home, "openai", "magpie")
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 3 {
		t.Errorf("relabelled %v, want the three naming no provider", moved)
	}
	got, more, err := MoveRecentCodexThreads(home, "myrelay", "magpie", time.Time{}, 64<<20)
	if err != nil || more || len(got) != 1 || got[0].ID != relay {
		t.Fatalf("the relay's: %+v more %v %v", got, more, err)
	}
	for id := range paths {
		if p, _, _ := threadProvider(t, db, id); p != "magpie" {
			t.Errorf("row %s on %q, want magpie", id, p)
		}
		b, _ := os.ReadFile(paths[id])
		if !bytes.Equal(b, bodies[id]) {
			t.Errorf("%s: the file changed:\n%s", id, b)
		}
	}
}

// A session_meta past a megabyte (a user's own instructions in it) was
// skipped without a word: relabelHead read the first megabyte and found
// no line end, and the thread stayed on OpenAI.
func TestRelabelCodexThreadsLongFirstLine(t *testing.T) {
	_, home := manageSetup(t)
	const id = "019a0000-0000-7000-8000-0000000000b7"
	day := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	path := cxRollout(t, home, "sessions", id, "openai", day)
	b, _ := os.ReadFile(path)
	big, _ := json.Marshal(strings.Repeat("Use make. ", 220<<10))
	b = bytes.Replace(b, []byte(`"base_instructions":{"text":"x"}`), []byte(`"base_instructions":{"text":`+string(big)+`}`), 1)
	if i := bytes.IndexByte(b, '\n'); i < 2<<20 {
		t.Fatalf("first line %d bytes, want past 2MB", i)
	}
	os.WriteFile(path, b, 0o644)
	os.Chtimes(path, day, day)
	db := cxThreadRows(t, home, map[string]string{id: "openai"})
	d, _ := sql.Open("sqlite", db)
	d.Exec(`UPDATE threads SET rollout_path = ?`, path)
	d.Close()

	moved, err := RelabelCodexThreads(home, "openai", "magpie")
	if err != nil || len(moved) != 1 {
		t.Fatalf("moved %v %v", moved, err)
	}
	if p, _, _ := threadProvider(t, db, id); p != "magpie" {
		t.Fatalf("row on %q", p)
	}
	after, _ := os.ReadFile(path)
	if want := bytes.Replace(b, []byte(`"model_provider":"openai"`), []byte(`"model_provider":"magpie"`), 1); !bytes.Equal(after, want) {
		t.Fatal("the file isn't the same but for its provider")
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(day) {
		t.Fatalf("time %v, want %v kept", fi.ModTime(), day)
	}
}

// A packed thread past 30 days was left on OpenAI by the move of the
// packed ones, and the Codex app refused it. Every one moves now, a
// budget a call; the copy a budgeted move keeps goes from the trash after
// providerTrashKeep, and a move by hand keeps its copy.
func TestMovePackedCodexThreadsOfAnyAge(t *testing.T) {
	_, home := manageSetup(t)
	const id = "019a0000-0000-7000-8000-0000000000b8"
	day := time.Now().Add(-200 * 24 * time.Hour).Truncate(time.Second)
	path := cxRollout(t, home, "sessions", id, "openai", day)
	pack(t, path, false)
	db := filepath.Join(home, "state_5.sqlite")
	d, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, rollout_path TEXT NOT NULL, model_provider TEXT NOT NULL, title TEXT NOT NULL, archived INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO threads VALUES (?, ?, 'openai', 't', 0, ?)`, id, path, day.Unix()); err != nil {
		t.Fatal(err)
	}
	d.Close()
	moved, more, err := MovePackedCodexThreads(home, "openai", "magpie", time.Time{}, 64<<20)
	if err != nil || more || len(moved) != 1 {
		t.Fatalf("moved %+v more %v %v", moved, more, err)
	}
	if p, _, _ := threadProvider(t, db, id); p != "magpie" {
		t.Fatalf("row on %q", p)
	}
	if p := codexMetaProvider(path + zstSuffix); p != "magpie" {
		t.Fatalf("file on %q", p)
	}

	auto := moved[0].Backup
	if b, _ := os.ReadFile(filepath.Join(auto, "move.json")); !bytes.Contains(b, []byte(`"auto": true`)) {
		t.Fatalf("a budgeted move's copy not marked: %s", b)
	}
	byHand, err := MoveCodexThreadIDs(home, "magpie", "openai", []string{id})
	if err != nil || len(byHand) != 1 {
		t.Fatalf("by hand: %+v %v", byHand, err)
	}
	pruneProviderTrash(time.Now().Add(providerTrashKeep - time.Hour))
	for _, dir := range []string{auto, byHand[0].Backup} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("%s gone before its time: %v", filepath.Base(dir), err)
		}
	}
	pruneProviderTrash(time.Now().Add(providerTrashKeep + time.Hour))
	if _, err := os.Stat(auto); !os.IsNotExist(err) {
		t.Fatalf("a budgeted move's copy kept past its time: %v", err)
	}
	if _, err := os.Stat(byHand[0].Backup); err != nil {
		t.Fatalf("a move by hand lost its copy: %v", err)
	}
}
