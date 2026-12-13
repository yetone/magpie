package sessions

import (
	"runtime"
	"slices"
	"testing"
	"time"
)

// claudeMagpieSetup says claude-magpie is set up (there) and no other
// agent is installed to convert to.
func claudeMagpieSetup(t *testing.T, there bool) {
	oldThere, oldAgent := claudeMagpieThere, agentThere
	claudeMagpieThere = func() bool { return there }
	agentThere = func(string) bool { return false }
	t.Cleanup(func() { claudeMagpieThere, agentThere = oldThere, oldAgent })
}

// inFolderWant is the line a terminal of this system runs run by in cwd.
func inFolderWant(cwd, run string) string {
	if runtime.GOOS == "windows" {
		return "Set-Location -LiteralPath 'C:\\work\\it''s app'; " + run
	}
	return `cd '/work/it'\''s app' && ` + run
}

// A Claude Code session is carried on in claude-magpie (baranwang on X):
// the same file, picked up by `claude-magpie --resume <id>` in the
// session's folder, quoted for this system's shell, nothing converted.
// Offered only with claude-magpie set up, and never for a session in WSL,
// one only read, or another agent's.
func TestClaudeSessionCarriedToClaudeMagpie(t *testing.T) {
	claudeMagpieSetup(t, true)
	cwd := "/work/it's app"
	if runtime.GOOS == "windows" {
		cwd = `C:\work\it's app`
	}
	const id = "0b5a7b2e-1c4d-4f7e-9a3b-2d1e5f6a7b8c"
	s := Session{Agent: "claude", ID: id, Cwd: cwd, Path: "/p/" + id + ".jsonl"}
	got := carries(s)
	want := []Carry{{Agent: ClaudeMagpie, Command: inFolderWant(cwd, "claude-magpie --resume "+id)}}
	if !slices.Equal(got, want) {
		t.Fatalf("carries %+v, want %+v", got, want)
	}
	if r := resumeCommand("", "claude", id, cwd, s.Path); r != inFolderWant(cwd, "claude --resume "+id) {
		t.Fatalf("plain claude resumes with %q", r)
	}
	// claude-magpie comes before the agents a session is converted for
	agentThere = func(a string) bool { return a == "codex" }
	if got := carries(s); len(got) != 2 || got[0].Agent != ClaudeMagpie || got[1] != (Carry{Agent: "codex", Convert: true}) {
		t.Fatalf("with Codex too: %+v", got)
	}
	agentThere = func(string) bool { return false }
	for _, other := range []Session{
		{Agent: "claude", ID: id, Cwd: cwd, Path: s.Path, WSL: "Ubuntu"},
		{Agent: "claude", ID: id, Cwd: cwd, Path: s.Path, ReadOnly: true},
		{Agent: "claude", ID: "not an id; rm -rf ~", Cwd: cwd, Path: s.Path},
		{Agent: "codex", ID: id, Cwd: cwd, Path: s.Path},
		{Agent: "cindy", ID: id, Cwd: cwd, Path: s.Path},
	} {
		if c := carries(other); c != nil {
			t.Fatalf("%+v carried: %+v", other, c)
		}
	}
	claudeMagpieSetup(t, false)
	if c := carries(s); c != nil {
		t.Fatalf("carried with claude-magpie not set up: %+v", c)
	}
}

// A Claude Code session whose last turn went through magpie's gateway is
// claude-magpie's: Resume is claude-magpie's line and the carry is plain
// claude's. One last run in plain claude after (the gateway's last call
// long before its last turn), or never through the gateway, stays plain
// claude's. The listed carry is never written in place.
func TestClaudeSessionSideByGateway(t *testing.T) {
	claudeMagpieSetup(t, true)
	last := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	listed := func() Session {
		s := Session{Agent: "claude", ID: "c-1", Cwd: "/w", Path: "/w/c-1.jsonl", Last: last}
		s.Resume = resumeCommand("", "claude", s.ID, s.Cwd, s.Path)
		s.Carry = carries(s)
		return s
	}
	plain, magpie := "cd '/w' && claude --resume c-1", "cd '/w' && claude-magpie --resume c-1"
	if runtime.GOOS == "windows" {
		plain, magpie = "Set-Location -LiteralPath '/w'; claude --resume c-1", "Set-Location -LiteralPath '/w'; claude-magpie --resume c-1"
	}
	s := listed()
	shared := s.Carry
	ClaudeSide(&s, last.Add(-30*time.Second))
	if s.Resume != magpie || !slices.Equal(s.Carry, []Carry{{Agent: "claude", Command: plain}}) {
		t.Fatalf("last turn through magpie: resume %q carry %+v", s.Resume, s.Carry)
	}
	if shared[0].Agent != ClaudeMagpie {
		t.Fatalf("the listed carry was written in place: %+v", shared)
	}
	for what, at := range map[string]time.Time{
		"never through magpie":           {},
		"plain claude after magpie's":    last.Add(-time.Hour),
		"plain claude six minutes after": last.Add(-6 * time.Minute),
	} {
		s := listed()
		ClaudeSide(&s, at)
		if s.Resume != plain || !slices.Equal(s.Carry, []Carry{{Agent: ClaudeMagpie, Command: magpie}}) {
			t.Fatalf("%s: resume %q carry %+v", what, s.Resume, s.Carry)
		}
	}
	// nothing to turn to without claude-magpie set up
	claudeMagpieSetup(t, false)
	s = listed()
	ClaudeSide(&s, last)
	if s.Resume != plain || s.Carry != nil {
		t.Fatalf("without claude-magpie: resume %q carry %+v", s.Resume, s.Carry)
	}
}
