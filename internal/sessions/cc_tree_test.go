package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// shangyuan0818 on X: Claude Code transcripts in folders below a project's
// (~/.claude/projects/xxx/yyy/) were read by neither Usage nor Sessions;
// ccusage reads projects/**/*.jsonl. A session in a folder of the user's
// is read, an agent filed in a folder its run names below subagents/ is
// its session's, a run's journal isn't a transcript, and a session's file
// kept twice is counted once.
func TestCallsNestedClaudeFolders(t *testing.T) {
	d := setupCalls(t)
	proj := filepath.Join(d.claude, "projects", "-work-app")
	writeLines(t, filepath.Join(proj, "sess1.jsonl"), claudeMsg("m1", "claude-opus-5-5", 1, 2, 3, 4, 1))
	subs := filepath.Join(proj, "sess1", "subagents")
	side := func(id string, sec int) string {
		return swap(claudeMsg(id, "claude-sonnet-5-5", 5, 6, 7, 8, sec), `"isSidechain":false`, `"isSidechain":true`)
	}
	// an agent in a folder of its run's, one deeper in a workflow's
	writeLines(t, filepath.Join(subs, "review", "agent-r1.jsonl"), side("r1", 2))
	writeLines(t, filepath.Join(subs, "workflows", "wf_a1b2c3", "step-2", "agent-w2.jsonl"), side("w2", 3))
	writeLines(t, filepath.Join(subs, "review", "journal.jsonl"), claudeMsg("j1", "claude-sonnet-5-5", 100, 100, 0, 0, 4))
	// a session in a folder of the user's, two deep, and a copy of
	// sess1's kept beside it
	other := swap(claudeMsg("m2", "claude-opus-5-5", 9, 9, 9, 9, 5), `"sessionId":"sess1"`, `"sessionId":"sess2"`)
	writeLines(t, filepath.Join(proj, "yyy", "zzz", "sess2.jsonl"), other)
	writeLines(t, filepath.Join(proj, "yyy", "sess1.jsonl"), claudeMsg("m1", "claude-opus-5-5", 1, 2, 3, 4, 1))
	// tool results are never read
	writeLines(t, filepath.Join(proj, "sess1", "tool-results", "x.jsonl"), claudeMsg("t1", "claude-opus-5-5", 50, 50, 0, 0, 6))

	cs := Calls(time.Time{})
	want := []Call{
		{Time: callT0.Add(5 * time.Second), Agent: "claude", Session: "sess2", Model: "claude-opus-5-5", Tokens: Tokens{9, 9, 9, 9, 0}, RequestID: "req_m2", Cwd: "/work/app"},
		{Time: callT0.Add(3 * time.Second), Agent: "claude", Session: "sess1", Model: "claude-sonnet-5-5", Tokens: Tokens{5, 6, 7, 8, 0}, RequestID: "req_w2", Cwd: "/work/app"},
		{Time: callT0.Add(2 * time.Second), Agent: "claude", Session: "sess1", Model: "claude-sonnet-5-5", Tokens: Tokens{5, 6, 7, 8, 0}, RequestID: "req_r1", Cwd: "/work/app"},
		{Time: callT0.Add(1 * time.Second), Agent: "claude", Session: "sess1", Model: "claude-opus-5-5", Tokens: Tokens{1, 2, 3, 4, 0}, RequestID: "req_m1", Cwd: "/work/app"},
	}
	if len(cs) != len(want) {
		t.Fatalf("want %d calls, got %d: %+v", len(want), len(cs), cs)
	}
	for i := range want {
		if bare(cs[i]) != want[i] {
			t.Errorf("call %d:\n got %+v\nwant %+v", i, bare(cs[i]), want[i])
		}
	}
	for _, c := range cs {
		if got, want := SubagentOf(c.File), map[string]string{"req_r1": "r1", "req_w2": "w2"}[c.RequestID]; got != want {
			t.Errorf("SubagentOf(%s) = %q, want %q", c.File, got, want)
		}
	}
}

// Sessions finds them too: a session in a folder of the user's is listed,
// and an agent in a folder below subagents/ is one of its session's
// subagents, by Find and FindOne alike.
func TestFindNestedClaudeFolders(t *testing.T) {
	claude, _ := setup(t)
	app := filepath.Join(claude, "projects", "-work-app")
	const main, nested = "11111111-2222-3333-4444-555555555555", "44444444-2222-3333-4444-555555555555"
	b, err := os.ReadFile(filepath.Join(app, main, "subagents", "agent-a1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(app, main, "subagents", "review", "agent-r1.jsonl"), strings.TrimSpace(string(b)))
	b, err = os.ReadFile(filepath.Join(app, "22222222-2222-3333-4444-555555555555.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(app, "yyy", nested+".jsonl"), strings.ReplaceAll(strings.TrimSpace(string(b)), "22222222-2222", "44444444-2222"))
	Reset()

	if !slices.ContainsFunc(ListAgent("claude"), func(m Managed) bool { return m.ID == nested }) {
		t.Errorf("the session in projects/-work-app/yyy/ isn't listed")
	}
	for _, id := range []string{main, nested} {
		Reset()
		want, ok := Find("claude", id)
		if !ok {
			t.Errorf("Find(claude:%s): not found", id)
			continue
		}
		Reset()
		one, _ := FindOne("claude", id)
		g, _ := json.Marshal(one)
		w, _ := json.Marshal(want)
		if string(g) != string(w) {
			t.Errorf("FindOne(claude:%s) =\n%s\nFind gives\n%s", id, g, w)
		}
		if id != main {
			continue
		}
		var subs []string
		for _, s := range want.Subagents {
			subs = append(subs, s.ID)
		}
		slices.Sort(subs)
		if !slices.Equal(subs, []string{"a1", "r1"}) {
			t.Errorf("subagents of %s: %v, want [a1 r1]", id, subs)
		}
	}
}

// What a Claude Code file is, by its path, at any depth: the session it
// belongs to, the subagent it is, and the Claude Code folder it is kept in.
func TestClaudePathsNested(t *testing.T) {
	root := filepath.Join(t.TempDir(), "claude")
	p := func(parts ...string) string {
		return filepath.Join(append([]string{root, "projects", "-work-app"}, parts...)...)
	}
	for _, c := range []struct {
		path, session, subagent string
	}{
		{p("s1.jsonl"), "s1", ""},
		{p("yyy", "zzz", "s2.jsonl"), "s2", ""},
		{p("s1", "subagents", "agent-a1.jsonl"), "s1", "a1"},
		{p("s1", "subagents", "workflows", "wf_1", "agent-w1.jsonl"), "s1", "w1"},
		{p("s1", "subagents", "review", "agent-r1.jsonl"), "s1", "r1"},
		{p("s1", "subagents", "workflows", "wf_1", "step", "agent-d1.jsonl"), "s1", "d1"},
		{p("yyy", "s3", "subagents", "agent-b1.jsonl"), "s3", "b1"},
		// a project's own subagents/ is no session's
		{p("subagents", "x.jsonl"), "x", ""},
	} {
		if got := sessionOfPath(c.path); got != c.session {
			t.Errorf("sessionOfPath(%s) = %q, want %q", c.path, got, c.session)
		}
		if got := SubagentOf(c.path); got != c.subagent {
			t.Errorf("SubagentOf(%s) = %q, want %q", c.path, got, c.subagent)
		}
		if got := claudeDirOf(c.path); got != root {
			t.Errorf("claudeDirOf(%s) = %q, want %q", c.path, got, root)
		}
	}
}
