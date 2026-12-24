package gateway

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// titled asks h for a title, a one-off ask, and gives back its run's
// Claude Code, by process id.
func (h *resumeHarness) titled() int {
	h.t.Helper()
	body := `{"model":"claude-sonnet-5","max_tokens":100,"messages":[{"role":"user","content":"title this"}]}`
	var u Usage
	if code, msg := h.s.serveClaudeSubscription(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u); code != 200 {
		h.t.Fatalf("%d %s", code, msg)
	}
	b := h.s.subscription
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, run := range b.runs {
		return run.pid()
	}
	h.t.Fatal("the title's run is gone with its reply")
	return 0
}

// A run let go just before magpie ends is no longer counted among the runs,
// while its Claude Code is still ending: magpie waits for it as for the
// others, or the one that doesn't end by itself is killed by no one.
func TestQuitWaitsForAClaudeCodeLetGoBefore(t *testing.T) {
	h := newScriptHarness(t, "ok", `trap 'sleep 1; exit 0' TERM`)
	pid := h.titled()
	b := h.s.subscription
	b.mu.Lock()
	var run *subscriptionRun
	for _, r := range b.runs {
		run = r
	}
	b.mu.Unlock()
	run.abort()
	b.mu.Lock()
	left := len(b.runs)
	b.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d run(s) after it was let go, want none", left)
	}
	if !alive(pid) {
		t.Fatal("the Claude Code ended at once, so there is nothing to wait for")
	}
	b.abortAll()
	if alive(pid) {
		t.Fatal("magpie ended with a Claude Code it let go still there")
	}
	// and is let go of once its end is noted, moments after
	<-run.exited
	run.mu.Lock()
	run.mu.Unlock()
	if _, still := b.leaving.Load(run); still {
		t.Error("a run that ended is still kept as leaving")
	}
}

// A title's session is shelved as its reply ends, and Claude Code writes the
// reply's line in it after that. Kept for the next start before the line is
// there, it was resumed with the ask and no answer (#10125's, by a restart).
func TestQuitKeepsNoTitleWithoutItsReply(t *testing.T) {
	cutWaits(t, time.Minute)
	h := newResumeHarness(t) // its Claude Code never writes the line
	h.titled()
	h.ask("rules A", "a1") // and one that is kept
	b := h.s.subscription
	b.mu.Lock()
	var oneOffs int
	for _, s := range b.shelf {
		if s.oneOff && s.saved() {
			oneOffs++
		}
	}
	b.mu.Unlock()
	if oneOffs != 1 {
		t.Fatalf("%d titles on the shelf with their session, want 1", oneOffs)
	}
	b.abortAll()
	data, err := os.ReadFile(shelfPath())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"session":`); n == 0 {
		t.Fatalf("no session kept for the next start:\n%s", data)
	}
	if strings.Contains(string(data), `"oneOff":true`) {
		t.Fatalf("a title's session was kept with no reply in it:\n%s", data)
	}
}
