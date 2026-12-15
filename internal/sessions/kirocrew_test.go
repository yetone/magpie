package sessions

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const crewMeta = `{"_type": "metadata", "title": "Review", "project": "/work/app", "created_at": "2026-12-01T08:00:00.123456+08:00", "updated_at": "2026-12-01T08:00:02.123456+08:00"}`

func TestKiroCrewSessions(t *testing.T) {
	consentHome(t)
	path := filepath.Join(os.Getenv("HOME"), ".kiro", "crew", "sessions", "dashboard_member-a.b-17.jsonl")
	writeLines(t, path, crewMeta,
		`{"role":"user","content":"Fix \u767b\u5f55\u95ee\u9898","ts":"2026-12-01T08:00:01+08:00","meta":{"human":true}}`,
		`{"role": "tool", "content": "hidden output"}`,
		`{"role":"assistant","content":"hidden summary","meta":{"kind":"compaction"}}`,
		`{"role":"inject","content":"hidden instruction"}`,
		`{"role":"assistant","content":"All done","ts":"2026-12-01T08:00:02+08:00","meta":{"turn_stats":{"model":"m1","credits":2}}}`)
	if !slices.Contains(Found(), "kirocrew") || len(ListAgent("kirocrew")) != 0 {
		t.Fatal("Crew should be found but unread before consent")
	}
	if err := SetReads(nil, map[string]bool{"kirocrew": true}); err != nil {
		t.Fatal(err)
	}
	rows := ListAgent("kirocrew")
	if len(rows) != 1 {
		t.Fatalf("got %d sessions", len(rows))
	}
	r := rows[0]
	if r.ID != "dashboard_member-a.b-17" || r.Cwd != "/work/app" || r.Title != "Review" || r.Messages != 2 || r.Last.Sub(r.Start) != 2*time.Second {
		t.Fatalf("session %+v", r)
	}
	if !r.ReadOnly || r.Deletable || r.Resume != "" || !r.Transcript || len(r.Carry) != 0 || r.Cost != 0 || !r.Tokens.zero() {
		t.Fatalf("permissions or spend %+v", r)
	}
	got, ok := Find("kirocrew", r.ID)
	if !ok || got.Path != path || len(got.Models) != 1 || got.Models[0].Model != "m1" {
		t.Fatalf("Find: %+v", got)
	}
	tr, err := TranscriptOf(got)
	if err != nil || len(tr.Parts) != 2 || tr.Parts[0].Text != "Fix 登录问题" || tr.Parts[1].Model != "m1" {
		t.Fatalf("transcript %+v, %v", tr, err)
	}
	ctx := t.Context()
	for q, want := range map[string]bool{"登录问题": true, "fix 登录": true, "all done": true, "hidden": false} {
		if _, hit, err := SearchSession(ctx, got, NeedleOf(q)); err != nil || hit != want {
			t.Errorf("search %q: %t, %v", q, hit, err)
		}
	}
	idx := saidTestIndex(t, saidSessions)
	result, err := idx.search(ctx, NeedleOf("登录问题"), "kirocrew", 10)
	if err != nil || !slices.Equal(saidAgents(result), []string{"kirocrew:" + got.ID}) {
		t.Fatalf("indexed search %+v, %v", result, err)
	}
	if err := SetReads(nil, map[string]bool{"kirocrew": false}); err != nil {
		t.Fatal(err)
	}
	if len(ListAgent("kirocrew")) != 0 {
		t.Error("still listed after consent revoked")
	}
	if _, err := TranscriptOf(got); !errors.Is(err, ErrNotRead) {
		t.Errorf("cached transcript after revocation: %v", err)
	}
	if _, _, err := SearchSession(ctx, got, NeedleOf("fix")); !errors.Is(err, ErrNotRead) {
		t.Errorf("cached search after revocation: %v", err)
	}
}

func TestKiroCrewOnlyListsDialogue(t *testing.T) {
	setupCalls(t)
	home := t.TempDir()
	t.Setenv("KIROCREW_HOME", home)
	dir := filepath.Join(home, "sessions")
	writeLines(t, filepath.Join(dir, "named.jsonl"), crewMeta,
		`{"role":"tool","content":"not a conversation"}`)
	writeLines(t, filepath.Join(dir, "reply.jsonl"), `{"_type":"metadata"}`,
		`{"role":"assistant","content":"Scheduled result"}`)
	if rows := ListAgent("kirocrew"); len(rows) != 1 || rows[0].ID != "reply" {
		t.Fatalf("wanted only the reply in the desktop list, got %d rows", len(rows))
	}
	got := List(All)
	if len(got) != 1 || got[0].ID != "reply" || got[0].Title != "Scheduled result" {
		t.Fatalf("sessions with dialogue: %+v", got)
	}
}

func TestKiroCrewRewrite(t *testing.T) {
	setupCalls(t)
	home := t.TempDir()
	t.Setenv("KIROCREW_HOME", home)
	dir := filepath.Join(home, "sessions")
	path := filepath.Join(dir, "one.jsonl")
	writeLines(t, filepath.Join(dir, "attachments", "other.jsonl"), crewMeta)
	writeLines(t, filepath.Join(dir, "one.jsonl.lock"), crewMeta)
	writeLines(t, filepath.Join(dir, "unrelated.jsonl"), `{"role":"user","content":"wrong file"}`)
	writeLines(t, path, crewMeta, `{"role":"user","content":"first"}`)
	if err := os.Symlink(path, filepath.Join(dir, "link.jsonl")); err != nil {
		t.Logf("symlink unavailable: %v", err)
	}
	if got := ListAgent("kirocrew"); len(got) != 1 || got[0].Title != "Review" {
		t.Fatalf("before rewrite: %+v", got)
	}
	writeLines(t, path, `{"_type":"metadata","model":"m2"}`, `{broken`, `{"role":"user","content":"New prompt"}`)
	appendText(t, path, `{"role":"assistant","content":"partial`)
	if got := ListAgent("kirocrew"); len(got) != 1 || got[0].Title != "New prompt" || got[0].Messages != 1 || len(got[0].Models) != 1 || got[0].Models[0].Model != "m2" {
		t.Fatalf("after rewrite: %+v", got)
	}
	appendText(t, path, "\"}\n")
	if got := ListAgent("kirocrew"); len(got) != 1 || got[0].Messages != 2 {
		t.Fatalf("finished line: %+v", got)
	}
}

// Polls reuse only the file check. A changed header must be read again
// even when the file keeps its name.
func TestKiroCrewHeaderRefresh(t *testing.T) {
	setupCalls(t)
	home := t.TempDir()
	t.Setenv("KIROCREW_HOME", home)
	path := filepath.Join(home, "sessions", "one.jsonl")
	writeLines(t, path, crewMeta, `{"role":"user","content":"original"}`)
	c := &readCounter{n: map[string]int{}}
	scanHook = func(p string, _ int64) { c.saw(p) }
	t.Cleanup(func() { scanHook = nil })
	if fs := kiroCrewFiles(); len(fs) != 1 || len(c.take()) != 1 {
		t.Fatal("initial header not read")
	}
	if fs := kiroCrewFiles(); len(fs) != 1 || len(c.take()) != 0 {
		t.Fatal("unchanged file reopened")
	}
	writeLines(t, path, `{"_type":"something_else"}`, `{"role":"user","content":"unrelated"}`)
	if fs := kiroCrewFiles(); len(fs) != 0 {
		t.Fatal("stale header still listed")
	}
	writeLines(t, path, crewMeta)
	if fs := kiroCrewFiles(); len(fs) != 0 {
		t.Fatal("listed before the first message")
	}
	appendText(t, path, `{"role":"user","content":"ready"}`+"\n")
	if fs := kiroCrewFiles(); len(fs) != 1 {
		t.Fatal("first message missed")
	}
}

func crewTestSession(t *testing.T) (path, header string) {
	t.Helper()
	consentHome(t)
	if err := SetReads(nil, map[string]bool{"kirocrew": true}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(os.Getenv("HOME"), ".kiro", "crew", "sessions", "sample.jsonl"),
		`{"_type":"metadata","memory_mode":"persistent","project":` + string(jsonLine(t.TempDir())) + `}`
}

// Crew restores the previous activity time on housekeeping writes.
func crewRewrite(t *testing.T, path, header, body string) {
	t.Helper()
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, path, header, body)
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(path); err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("test needs the original size and mtime: %v", err)
	}
}

const crewHuman = `{"role":"user","content":"alpha","meta":{"human":true}}`

func TestKiroCrewPrivacy(t *testing.T) {
	path, header := crewTestSession(t)
	writeLines(t, path, header, crewHuman)
	s, ok := Find("kirocrew", "sample")
	if !ok {
		t.Fatal("missing persistent session")
	}
	idx := saidTestIndex(t, saidSessions)
	search := func() int {
		found, err := idx.search(t.Context(), NeedleOf("alpha"), "kirocrew", 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(found.Hits)
	}
	if search() != 1 {
		t.Fatal("missing original search hit")
	}
	for _, mode := range []string{"incognito ", " temporary", "unexpected"} {
		crewRewrite(t, path, strings.Replace(header, "persistent", mode, 1), crewHuman)
		if len(ListAgent("kirocrew")) != 0 || len(List(All)) != 0 {
			t.Errorf("%q listed", mode)
		}
		if _, found := Find("kirocrew", "sample"); found {
			t.Errorf("%q found", mode)
		}
		if tr, _ := TranscriptOf(s); len(tr.Parts) != 0 {
			t.Errorf("%q readable through stale row", mode)
		}
		if search() != 0 {
			t.Errorf("%q returned by existing index", mode)
		}
	}
	crewRewrite(t, path, header, crewHuman)
	if _, found := Find("kirocrew", "sample"); !found {
		t.Error("persistent session did not return")
	}
}

func TestKiroCrewPreservedMtime(t *testing.T) {
	path, header := crewTestSession(t)
	writeLines(t, path, header, crewHuman)
	s, ok := Find("kirocrew", "sample")
	if !ok || s.Title != "alpha" {
		t.Fatal("missing first title")
	}
	idx := saidTestIndex(t, saidSessions)
	if hits, err := idx.search(t.Context(), NeedleOf("alpha"), "kirocrew", 10); err != nil || len(hits.Hits) != 1 {
		t.Fatalf("initial index: %v", err)
	}
	crewRewrite(t, path, header, strings.Replace(crewHuman, "alpha", "bravo", 1))
	if latest, ok := Find("kirocrew", "sample"); !ok || latest.Title != "bravo" {
		t.Error("stale title")
	}
	idx.stale()
	if hits, err := idx.search(t.Context(), NeedleOf("bravo"), "kirocrew", 10); err != nil || len(hits.Hits) != 1 {
		t.Errorf("stale search index: %v", err)
	}
}
