package sessions

import (
	"fmt"
	"testing"
	"time"
)

// TestClaudeWeightFollowsChanges: weight is kept once asked, so every
// change a line makes to the window has to be seen by the next ask, or
// the revision budget trims by a stale size.
func TestClaudeWeightFollowsChanges(t *testing.T) {
	r := &claudeUsageState{}
	s := &state{}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	check := func(step string) {
		t.Helper()
		if got, want := r.weight(), r.countWeight(); got != want {
			t.Fatalf("%s: weight %d, counted %d", step, got, want)
		}
		if got, want := r.weight(), r.countWeight(); got != want {
			t.Fatalf("%s, asked again: weight %d, counted %d", step, got, want)
		}
	}
	check("empty")
	for i := 0; i < 3*claudeRevisionEntries; i++ {
		m := r.message(fmt.Sprintf("msg%d", i%(claudeRevisionEntries/2)), fmt.Sprintf("req%d", i%7))
		check(fmt.Sprintf("line %d before finish", i))
		at = at.Add(time.Second)
		ccCount(s, m, at, "claude-x", Tokens{Input: i}, true)
		ccTool(s, m, at, fmt.Sprintf("tool%d", i%5), fmt.Sprintf("Name%d", i%3), "")
		if m.Blocks == nil {
			m.Blocks = map[string]bool{}
		}
		m.Blocks[fmt.Sprintf("b%d", i)] = true
		r.finish(m)
		check(fmt.Sprintf("line %d", i))
	}
	c := r.clone()
	if got, want := c.weight(), c.countWeight(); got != want {
		t.Fatalf("clone: weight %d, counted %d", got, want)
	}
	w := claudeWindowOf(r.window())
	if got, want := w.weight(), w.countWeight(); got != want {
		t.Fatalf("window read back: weight %d, counted %d", got, want)
	}
}
