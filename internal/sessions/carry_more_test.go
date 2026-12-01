package sessions

import (
	"path/filepath"
	"strings"
	"testing"
)

// Raft's and Cindy's agents (Pi's own files) and Qoder's CLI (Claude Code's
// form, qodercli 1.1.89's lines) go on in the six agents that are written:
// omp forks the Pi files as they are, the rest are converted, and what the
// user said arrives. Nothing is written for them.
func TestCarryFromRaftCindyQoder(t *testing.T) {
	oldThere, oldOmp := agentThere, ompThere
	agentThere = func(string) bool { return true }
	ompThere = func() bool { return true }
	t.Cleanup(func() {
		agentThere, ompThere = oldThere, oldOmp
		carriedMu.Lock()
		carried = map[carryKey]CarryResult{}
		carriedMu.Unlock()
	})
	users := func(items []carryItem) string {
		var out []string
		for _, it := range items {
			if it.Kind == "user" {
				out = append(out, it.Text)
			}
		}
		return strings.Join(out, "|")
	}
	read := func(r CarryResult) []carryItem {
		t.Helper()
		var items []carryItem
		var err error
		switch r.Agent {
		case "claude":
			items, err = claudeCarryItems(r.Path)
		case "codex":
			items, err = codexCarryItems(r.Path)
		case "pi", "omp":
			items, err = piCarryItems(r.Path)
		}
		if err != nil {
			t.Fatal(err)
		}
		return items
	}

	a, _ := raftSetup(t, "")
	rf := find(t, List(0), "raft", raftParent)
	if got := carryNames(rf.Carry); got != "omp(native),claude,codex,opencode,grok,pi" {
		t.Fatalf("raft carries %s", got)
	}
	if !strings.Contains(rf.Carry[0].Command, "omp --fork ") || !strings.Contains(rf.Carry[0].Command, argQuote(rf.Path)) {
		t.Fatalf("raft's omp line %q", rf.Carry[0].Command)
	}
	r, err := CarryOver(rf, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if got := users(read(r)); got != "ping|again" {
		t.Fatalf("raft to codex: users %q", got)
	}
	if !strings.Contains(r.Command, "codex resume "+r.ID) || !strings.Contains(r.Command, argQuote(a)) {
		t.Fatalf("raft to codex: %+v", r)
	}
	if _, err := CarryOver(rf, "raft"); err == nil {
		t.Fatal("a session was written for Raft")
	}

	cindySetup(t)
	cn := find(t, List(0), "cindy", raftParent)
	if got := carryNames(cn.Carry); got != "omp(native),claude,codex,opencode,grok,pi" {
		t.Fatalf("cindy carries %s", got)
	}
	r, err = CarryOver(cn, "pi")
	if err != nil {
		t.Fatal(err)
	}
	if got := users(read(r)); got != "ping|again" || !strings.Contains(r.Command, "pi --session "+r.ID) {
		t.Fatalf("cindy to pi: users %q, %+v", got, r)
	}

	home := setupAgents(t)
	copyTree(t, "testdata/qoder-1.1.89/qoder", filepath.Join(home, ".qoder"))
	copyTree(t, "testdata/qoder-1.1.89/qoder-cn", filepath.Join(home, ".qoder-cn"))
	Reset()
	for _, c := range []struct{ agent, id, to string }{
		{"qoder", "5f0c9a3e-2b7d-4c1a-9e8f-3a6b1d2c4e51", "omp"},
		{"qoder-cn", "7a2e4c6b-8d1f-4a3e-b5c7-9e0d2f4a6b83", "claude"},
	} {
		q := find(t, List(0), c.agent, c.id)
		if got := carryNames(q.Carry); got != "claude,codex,opencode,grok,pi,omp" {
			t.Fatalf("%s carries %s", c.agent, got)
		}
		r, err := CarryOver(q, c.to)
		if err != nil {
			t.Fatalf("%s to %s: %v", c.agent, c.to, err)
		}
		items := read(r)
		if len(items) == 0 || items[0].Kind != "user" {
			t.Fatalf("%s to %s: %+v", c.agent, c.to, items)
		}
		t.Logf("%s to %s: users %q", c.agent, c.to, users(items))
	}
	q := find(t, List(0), "qoder", "5f0c9a3e-2b7d-4c1a-9e8f-3a6b1d2c4e51")
	r, _ = CarryOver(q, "omp")
	if got := users(read(r)); got != "Read main.go|Thanks" {
		t.Fatalf("qoder to omp: users %q", got)
	}
	calls := 0
	for _, it := range read(r) {
		if it.Kind == "call" {
			calls++
		}
	}
	if calls != 0 {
		// Read goes over as the agent's own words, not a call
		t.Fatalf("qoder to omp: %d calls", calls)
	}
}
