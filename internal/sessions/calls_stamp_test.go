package sessions

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// CallsStamp stays while the files Calls reads are as they were, and moves
// when one is written to, touched, added or removed.
func TestCallsStampMovesWithTheFiles(t *testing.T) {
	d := setupCalls(t)
	p := filepath.Join(d.claude, "projects", "-p", "s1.jsonl")
	writeLines(t, p, claudeMsg("a", "claude-opus-5-5", 1, 1, 0, 0, 0))
	at := callT0
	os.Chtimes(p, at, at)
	first := CallsStamp()
	Calls(time.Time{})
	if again := CallsStamp(); again != first {
		t.Fatal("the stamp moved with no file changed")
	}
	steps := []struct {
		name string
		do   func()
	}{
		{"written", func() {
			writeLines(t, p, claudeMsg("a", "claude-opus-5-5", 1, 1, 0, 0, 0), claudeMsg("b", "claude-opus-5-5", 2, 2, 0, 0, 1))
			os.Chtimes(p, at, at)
		}},
		{"touched", func() { at = at.Add(time.Second); os.Chtimes(p, at, at) }},
		{"added", func() {
			q := filepath.Join(d.claude, "projects", "-p", "s2.jsonl")
			writeLines(t, q, claudeMsg("c", "claude-opus-5-5", 1, 1, 0, 0, 2))
		}},
		{"removed", func() { os.Remove(p) }},
	}
	last := first
	for _, s := range steps {
		s.do()
		now := CallsStamp()
		if now == last {
			t.Fatalf("a file %s left the stamp as it was", s.name)
		}
		last = now
	}
}
