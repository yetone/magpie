package provider

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// heldOpen makes p, old by three hours, and leaves it open and written to
// just now.
func heldOpen(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(p, was, was); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if _, err := f.WriteString("more"); err != nil {
		t.Fatal(err)
	}
}

// A conversation Antigravity holds open is a turn under way, and a session
// Claude Code would hold open is one written to. On Windows a folder's entry
// has such a file as it was when opened, hours before (#12048).
func TestHeldOpenFilesAreWrittenTo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	wal := filepath.Join(home, ".gemini", "antigravity", "conversations", "c1.db-wal")
	heldOpen(t, wal)
	if got := agyTurnWithin(time.Minute, home); got != wal {
		t.Errorf("agyTurnWithin = %q, want %q", got, wal)
	}
	since := time.Now().Add(-time.Hour)
	project := filepath.Join(t.TempDir(), "p")
	heldOpen(t, filepath.Join(project, "0199c0de-1111-7222-8333-444455556666.jsonl"))
	if !claudeWrittenSince(project, since, 0) {
		t.Error("claudeWrittenSince: a session written to just now isn't")
	}
	subagents := filepath.Join(t.TempDir(), "subagents")
	heldOpen(t, filepath.Join(subagents, "agent-1.jsonl"))
	if !claudeSubagentWrittenSince(subagents, since, 0) {
		t.Error("claudeSubagentWrittenSince: a subagent written to just now isn't")
	}
}
