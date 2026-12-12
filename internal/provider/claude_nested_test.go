package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// shangyuan0818 on X: Claude Code transcripts in folders below a project's
// were read nowhere. Claude Code counts as used when a session in a folder
// of the user's, or a subagent's in a folder below subagents/, was written
// to; a workflow run's journal isn't a session.
func TestClaudeUsedSinceNested(t *testing.T) {
	claudeHome(t)
	project := filepath.Join(filepath.Dir(claudeCredentialsPath()), "projects", "-Users-x-proj")
	const sid = "0199a1b2-c3d4-7e5f-8a9b-000000000001"
	now := time.Now()
	old, earlier := now.Add(-time.Hour), now.Add(-30*time.Minute)
	file := func(at time.Time, parts ...string) string {
		p := filepath.Join(append([]string{project}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	file(earlier, sid+".jsonl")
	agent := file(old, sid, "subagents", "review", "agent-r1.jsonl")
	file(now, sid, "subagents", "review", "journal.jsonl")
	file(now, sid, "tool-results", "x.jsonl")
	nested := file(old, "yyy", "zzz", "n.jsonl")
	since := now.Add(-time.Minute)
	if claudeUsedSince(since) {
		t.Fatal("used, with only a journal and a tool result written to")
	}
	os.Chtimes(agent, now, now)
	if !claudeUsedSince(since) {
		t.Fatal("not used, with a subagent below subagents/ just written to")
	}
	os.Chtimes(agent, old, old)
	os.Chtimes(nested, now, now)
	if !claudeUsedSince(since) {
		t.Fatal("not used, with a session in a folder of the user's just written to")
	}
}

// The minute's scan finds a refusal in a session in a folder of the
// user's, and in a subagent's file below subagents/ of a session written
// to lately, the one begun since the last scan read from its start.
func TestScanClaudeNestedRefusals(t *testing.T) {
	projects := scanHome(t)
	const sid = "0199a1b2-c3d4-7e5f-8a9b-000000000001"
	project := filepath.Join(projects, "-Users-x-proj")
	writeSession(t, filepath.Join(project, sid+".jsonl"), `{"type":"user"}`)
	agent := filepath.Join(project, sid, "subagents", "review", "agent-r1.jsonl")
	writeSession(t, agent, `{"type":"user"}`)
	nested := filepath.Join(project, "yyy", "zzz", "n.jsonl")
	writeSession(t, nested, `{"type":"user"}`)
	scanClaudeLimits()
	scanClaudeLimits()

	for _, c := range []struct{ name, path string }{
		{"a session in a folder of the user's", nested},
		{"a subagent's below subagents/", agent},
		{"a subagent's begun since", filepath.Join(project, sid, "subagents", "workflows", "wf_1", "step", "agent-w1.jsonl")},
	} {
		claudeLimitHit.Store(0)
		at := time.Now().Add(-time.Second)
		writeSession(t, c.path, claudeRefusalLine(at))
		scanClaudeLimits()
		if !claudeLimitHitAfter(at.Add(-time.Millisecond)) {
			t.Errorf("a refusal in %s not counted", c.name)
		}
	}
}

// The filesystem clock can lag the wall clock at the last scan. A new
// file in that tick counts, but an old file rediscovered when a session
// becomes active again must not replay a refusal.
func TestScanClaudeNestedClock(t *testing.T) {
	projects := scanHome(t)
	dir := filepath.Join(projects, "-proj", "folder")
	scanClaudeLimits()
	for i, lag := range []time.Duration{time.Second, 0, 5 * time.Millisecond, 10 * time.Millisecond} {
		claudeLimitHit.Store(0)
		at := time.Now().Add(-time.Second)
		path := filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i))
		writeSession(t, path, claudeRefusalLine(at))
		claudeTranscripts.scanned = at.Truncate(time.Second).UnixNano()
		mod := time.Unix(0, claudeTranscripts.scanned).Add(-lag)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		scanClaudeLimits()
		if got := claudeLimitHitAfter(at.Add(-time.Millisecond)); got != (lag < time.Second) {
			t.Errorf("file clock behind by %v: refusal counted = %v", lag, got)
		}
		claudeLimitHit.Store(0)
		scanClaudeLimits()
		if claudeLimitHitAfter(at.Add(-time.Millisecond)) {
			t.Error("read the same refusal twice")
		}
	}
}
