package gui

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// agentsHereKept is asked on every read of a session (ownSessionsOff via
// sessions.Reads), ~50,000 times as the Sessions page warms up. A look
// that is kept allocates nothing: joining HOME and PATH to tell a sandbox
// apart copied PATH each time, 44 MB of a warm-up's 613 MB on a test Mac.
// Another HOME or PATH is still looked at afresh.
func TestAgentsHereKeptAllocatesNothing(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", strings.Repeat("/opt/some/long/toolchain/bin:", 30)+"/usr/bin:/bin")
	looks := 0
	was := agentsHere
	agentsHere = func() bool { looks++; return true }
	t.Cleanup(func() {
		agentsHere = was
		agentsSeen.Lock()
		agentsSeen.at = agentsSeen.at.AddDate(-1, 0, 0) // the next test looks afresh
		agentsSeen.Unlock()
	})
	if !agentsHereKept() || looks != 1 {
		t.Fatalf("first ask: looks=%d, want 1", looks)
	}
	if n := testenv.AllocsPerRun(200, func() { agentsHereKept() }); n != 0 {
		t.Fatalf("a kept look allocates %v times per ask, want 0", n)
	}
	if looks != 1 {
		t.Fatalf("a kept look looked again: looks=%d", looks)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	agentsHereKept()
	if looks != 2 {
		t.Fatalf("another PATH wasn't looked at afresh: looks=%d", looks)
	}
	t.Setenv("HOME", t.TempDir())
	agentsHereKept()
	if looks != 3 {
		t.Fatalf("another HOME wasn't looked at afresh: looks=%d", looks)
	}
}
