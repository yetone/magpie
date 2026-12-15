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
	old := agentThere
	agentThere = func(id string) bool { return id == "codex" }
	t.Cleanup(func() { agentThere = old })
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
	if !r.ReadOnly || r.Deletable || r.Resume != "" || !r.Transcript || carryNames(r.Carry) != "codex" || r.Cost != 0 || !r.Tokens.zero() {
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
	if _, err := CarryOver(got, "codex"); !errors.Is(err, ErrNotRead) {
		t.Errorf("cached conversion after revocation: %v", err)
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

// Only an explicit conversion writes the target's file. The original
// stays a Crew conversation, even after another turn arrives.
func TestKiroCrewCarry(t *testing.T) {
	consentHome(t)
	old := agentThere
	agentThere = func(string) bool { return true }
	t.Cleanup(func() {
		agentThere = old
		carriedMu.Lock()
		clear(carried)
		carriedMu.Unlock()
	})
	dir := filepath.Join(os.Getenv("HOME"), ".kiro", "crew", "sessions")
	cwd := filepath.Join(t.TempDir(), "Crew's 项目")
	if err := os.Mkdir(cwd, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "crew-1.jsonl")
	meta := strings.Replace(crewMeta, `"/work/app"`, string(jsonLine(cwd)), 1)
	writeLines(t, path, meta,
		`{"role":"user","content":"Fix \u767b\u5f55","ts":"2026-12-01T08:00:01+08:00","meta":{"human":true}}`,
		`{"role":"inject","content":"ignored injection"}`,
		`{"role":"tool","content":"ignored output"}`,
		`{"role":"assistant","content":"ignored summary","meta":{"kind":"compaction"}}`,
		`{"role":"assistant","content":"Reviewed","ts":"2026-12-01T08:00:02+08:00"}`,
		`{"role":"user","content":"ignored synthetic prompt","meta":{"human":false}}`,
		`{"role":"assistant","content":"ignored automated response"}`,
		`{"role":"user","content":"下一步","meta":{"human":true}}`,
		`{"role":"assistant","content":"Test it"}`)
	before := sum(t, path)
	writeLines(t, filepath.Join(dir, "reply.jsonl"), meta, `{"role":"assistant","content":"A scheduled report"}`)
	if err := SetReads(nil, map[string]bool{"kirocrew": true}); err != nil {
		t.Fatal(err)
	}
	if s, ok := Find("kirocrew", "reply"); !ok || len(s.Carry) != 0 {
		t.Fatalf("reply only: %+v", s)
	}
	s, ok := Find("kirocrew", "crew-1")
	if !ok || !s.ReadOnly || s.Resume != "" || carryNames(s.Carry) != "codex,claude,pi" {
		t.Fatalf("source: %+v", s)
	}
	for _, x := range []struct {
		to, cmd string
		read    func(string) ([]carryItem, error)
	}{
		{"codex", "codex resume ", codexCarryItems},
		{"claude", "claude --resume ", claudeCarryItems},
		{"pi", "pi --session ", piCarryItems},
	} {
		r, err := CarryOver(s, x.to)
		if err != nil {
			t.Fatal(err)
		}
		if r.ID == "" || r.ID == s.ID || !strings.Contains(r.Command, x.cmd+r.ID) || !strings.Contains(r.Command, argQuote(cwd)) {
			t.Fatalf("target: %+v", r)
		}
		items, err := x.read(r.Path)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range items {
			got = append(got, it.Kind+"="+it.Text)
		}
		if strings.Join(got, "|") != "user=Fix 登录|assistant=Reviewed|user=下一步|assistant=Test it" || strings.Contains(sum(t, r.Path), "ignored") {
			t.Fatalf("%s: %q", x.to, got)
		}
		again, err := CarryOver(s, x.to)
		if err != nil || again != r {
			t.Fatalf("second click: %+v, %v", again, err)
		}
	}
	if _, err := CarryOver(s, "opencode"); err == nil {
		t.Fatal("converted for an unoffered target")
	}
	if sum(t, path) != before {
		t.Fatal("Crew source changed")
	}
	appendText(t, path, `{"role":"user","content":"Another turn","meta":{"human":true}}`+"\n")
	r, err := CarryOver(s, "codex")
	if err != nil || !strings.Contains(sum(t, r.Path), "Another turn") {
		t.Fatalf("new turn: %+v %v", r, err)
	}
	if err := SetReads(nil, map[string]bool{"kirocrew": false}); err != nil {
		t.Fatal(err)
	}
	if _, err := CarryOver(s, "codex"); !errors.Is(err, ErrNotRead) {
		t.Fatalf("cached copy after revocation: %v", err)
	}
}

func crewTestSession(t *testing.T) (path, header string) {
	t.Helper()
	consentHome(t)
	old := agentThere
	agentThere = func(string) bool { return true }
	t.Cleanup(func() {
		agentThere = old
		carriedMu.Lock()
		clear(carried)
		carriedMu.Unlock()
	})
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
	if _, err := CarryOver(s, "codex"); err != nil {
		t.Fatal(err)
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
		if _, err := CarryOver(s, "codex"); err == nil {
			t.Errorf("%q reused previous copy", mode)
		}
		if _, err := CarryOver(s, "pi"); err == nil {
			t.Errorf("%q created a new copy", mode)
		}
	}
	crewRewrite(t, path, header, crewHuman)
	if _, found := Find("kirocrew", "sample"); !found {
		t.Error("persistent session did not return")
	}
}

func TestKiroCrewHumanTurns(t *testing.T) {
	path, header := crewTestSession(t)
	const reply = `{"role":"assistant","content":"automated reply"}`
	for _, row := range []string{
		`{"role":"user","content":"automation"}`,
		`{"role":"user","content":"automation","meta":{"relay":true}}`,
		`{"role":"user","content":" [sent by session worker] automation"}`,
		`{"role":"user","content":"automation","meta":{"human":true,"steerState":"retracted"}}`,
	} {
		writeLines(t, path, header, row, reply)
		if s, ok := Find("kirocrew", "sample"); !ok || len(s.Carry) != 0 {
			t.Errorf("automated input offered: %s", row)
		}
	}
	const legacy = `{"role":"user","content":"old unmarked question"}`
	writeLines(t, path, `{"_type":"metadata"}`, legacy)
	s, ok := Find("kirocrew", "sample")
	if !ok || len(s.Carry) != 0 {
		t.Error("unmarked history should be preview only")
	}
	if tr, err := TranscriptOf(s); err != nil || len(tr.Parts) != 1 || tr.Parts[0].Text != "old unmarked question" {
		t.Fatal("lost legacy preview")
	}
	writeLines(t, path, header, reply, crewHuman, `{"role":"assistant","content":"first answer"}`,
		legacy, reply, `{"role":"user","content":"relay instruction","meta":{"relay":true}}`, reply,
		`{"role":"user","content":"second","meta":{"human":true}}`, `{"role":"assistant","content":"second answer"}`,
		`{"role":"user","content":"machine","meta":{"human":false}}`, reply)
	s, ok = Find("kirocrew", "sample")
	if !ok || len(s.Carry) != 3 {
		t.Fatal("missing human turns")
	}
	// Crew's relayed and machine rows are its own input, not the
	// conversation: the preview leaves them out too
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range tr.Parts {
		if p.Text == "relay instruction" || p.Text == "machine" {
			t.Errorf("the transcript shows Crew's own input %q", p.Text)
		}
	}
	for _, to := range []string{"codex", "claude", "pi"} {
		r, err := CarryOver(s, to)
		if err != nil {
			t.Fatal(err)
		}
		copy := sum(t, r.Path)
		for _, exclude := range []string{"automated reply", "old unmarked question", "relay instruction", "machine"} {
			if strings.Contains(copy, exclude) {
				t.Errorf("%s carried %q", to, exclude)
			}
		}
		for _, include := range []string{"alpha", "first answer", "second answer"} {
			if !strings.Contains(copy, include) {
				t.Errorf("%s lost %q", to, include)
			}
		}
	}
	writeLines(t, path, header, legacy, reply)
	if _, err := CarryOver(s, "codex"); err == nil {
		t.Fatal("stale action wrote a machine-only session")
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
	r, err := CarryOver(s, "codex")
	if err != nil {
		t.Fatal(err)
	}
	crewRewrite(t, path, header, strings.Replace(crewHuman, "alpha", "bravo", 1))
	if latest, ok := Find("kirocrew", "sample"); !ok || latest.Title != "bravo" {
		t.Error("stale title")
	}
	idx.stale()
	if hits, err := idx.search(t.Context(), NeedleOf("bravo"), "kirocrew", 10); err != nil || len(hits.Hits) != 1 {
		t.Errorf("stale search index: %v", err)
	}
	next, err := CarryOver(s, "codex")
	if err != nil || r.ID == next.ID || !strings.Contains(sum(t, next.Path), "bravo") {
		t.Errorf("stale conversion: %v", err)
	}
	if !strings.Contains(sum(t, r.Path), "alpha") {
		t.Error("overwrote the earlier copy")
	}
	if again, err := CarryOver(s, "codex"); err != nil || again != next {
		t.Error("repeat click did not reuse the new copy")
	}
}
