package gateway

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// giveRSS has every Claude Code run read as holding rss (over the budget
// when over), what its real process holds left out.
func giveRSS(t *testing.T, over bool, share int64) {
	t.Helper()
	old := claudeRunRSS
	claudeRunRSS = func(*proc.Tree) (int64, bool) {
		budget, _ := claudeRunBudget()
		budget = budget * share / 2
		if over {
			return budget + 1, true
		}
		return budget, true
	}
	wait := readingsOwned(t)
	t.Cleanup(func() {
		wait()
		claudeRunRSS = old
	})
}

// runLog takes the log for a test that drives Claude Code runs
// (catchLog), and has the test's sizeUp readings end with it. A reading
// logs what its run holds on a goroutine of its own, after the turn's
// reply: read from a plain bytes.Buffer, the test's log raced with it
// under -race (TestContextNudgedConversationGoesOnInItsRun on ubuntu CI
// at b1b5322494, since 7a7a01a0c4 took the reading off the request).
func runLog(t *testing.T) *lockedLog {
	t.Helper()
	l := catchLog(t)
	t.Cleanup(readingsOwned(t))
	return l
}

// readingsOwned has the test's sizeUp readings counted, and gives what
// waits for them to end, a run each let go included: one letting go as
// the test ended raced with its cleanup (claudeRoom put back).
//
// The test's readings are counted once: a second ask waits for the same
// ones, so whichever cleanup runs first waits, before anything it puts
// back. A reading a helper holds (hangRSS) is let go by the first wait,
// not only by the helper's own cleanup, which runs last when it was asked
// first.
func readingsOwned(t *testing.T) (wait func()) {
	t.Helper()
	if r := readingsNow; r != nil {
		return r.wait
	}
	r := &testReadings{}
	readingsNow = r
	old := sizeUpStart
	// the app's own start still starts it, so a test of where it runs
	// tests that
	sizeUpStart = func(read func()) {
		r.wg.Add(1)
		old(func() {
			defer r.wg.Done()
			read()
		})
	}
	return func() {
		r.wait()
		sizeUpStart = old
		readingsNow = nil
	}
}

// testReadings is the readings a test counts, and what lets go the ones
// held on purpose.
type testReadings struct {
	wg      sync.WaitGroup
	release []func()
}

func (r *testReadings) wait() {
	for _, f := range r.release {
		f()
	}
	r.wg.Wait()
}

// readingsNow is the readings counted now, nil between tests.
var readingsNow *testReadings

// A run that holds more than claudeRunBudget once its turn is whole is let
// go, not kept for the next turn: its session is shelved, and that turn
// resumes it in a new Claude Code, told only the new message (#3256: one
// kept for days reached 8 GiB and took the machine down).
func TestClaudeOversizedRunIsLetGoAndResumes(t *testing.T) {
	h := newScriptHarness(t, "ok", "")
	freshRoom(t, 4)
	giveRSS(t, true, 2)
	h.ask("rules A", "a1")
	var pidA string
	for pid := range h.runs() {
		pidA = pid
	}
	eventually(t, "the oversized run to end", func() bool {
		h.s.subscription.mu.Lock()
		defer h.s.subscription.mu.Unlock()
		return len(h.s.subscription.runs) == 0 && len(h.s.subscription.idle) == 0
	})
	h.ask("rules A", "a1", "a2")
	runs := h.runs()
	if len(runs) != 2 {
		t.Fatalf("runs: %v", runs)
	}
	resumed := false
	for pid, l := range runs {
		if pid != pidA && strings.Contains(l, "--resume s"+pidA) {
			resumed = true
			for _, line := range strings.Split(l, "\n") {
				if strings.HasPrefix(line, "told ") && strings.Contains(line, "a1") {
					t.Fatalf("the resumed run was told the conversation again:\n%s", l)
				}
			}
		}
	}
	if !resumed {
		t.Fatalf("the next turn didn't resume the oversized run's session s%s: %v", pidA, runs)
	}
}

// One within the budget is kept, and its next turn goes to the same
// Claude Code.
func TestClaudeRunWithinBudgetIsKept(t *testing.T) {
	h := newScriptHarness(t, "ok", "")
	freshRoom(t, 4)
	giveRSS(t, false, 2)
	h.ask("rules A", "a1")
	h.ask("rules A", "a1", "a2")
	if runs := h.runs(); len(runs) != 1 {
		t.Fatalf("a run within its budget wasn't kept: %v", runs)
	}
}

// A run waiting on its caller's tool results is let go past half as much
// again as the budget, and kept up to it.
func TestClaudeOversizedParkedRunIsLetGo(t *testing.T) {
	fakeClaudeCalling(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	giveRSS(t, false, 3)
	kept := askForCall(t, s, context.Background(), "read a file")
	giveRSS(t, true, 3)
	over := askForCall(t, s, context.Background(), "read another file")
	if t.Failed() {
		return
	}
	if n := leftover([]int{over}, 3*time.Second); n != 0 {
		t.Fatal("a run over its budget was kept waiting on its tool calls")
	}
	if !alive(kept) {
		t.Fatal("a run within its budget was let go")
	}
}

// The budget is an eighth of the memory magpie may use, a floor under it.
func TestClaudeRunBudgetScalesWithMemory(t *testing.T) {
	root := t.TempDir()
	putMeminfo(t, root, "MemTotal:       32505856 kB\n")
	oldGOOS, oldRoot := memGOOS, memRoot
	memGOOS, memRoot = "linux", root
	t.Cleanup(func() { memGOOS, memRoot = oldGOOS, oldRoot })
	budget := func() int64 {
		runBudget.Once = sync.Once{}
		n, _ := claudeRunBudget()
		return n
	}
	t.Cleanup(func() { runBudget.Once = sync.Once{} })
	if n := budget(); n != 32505856<<10/8 {
		t.Fatalf("31 GiB holds a run of %d MiB", n>>20)
	}
	putMeminfo(t, root, "MemTotal:       2097152 kB\n")
	if n := budget(); n != claudeRunFloor {
		t.Fatalf("2 GiB holds a run of %d MiB, not the floor", n>>20)
	}
	// under 2 GiB the floor would be more than half: a 512 MiB container
	// was ended by the kernel before a run reached it (precis1onz on X)
	for _, c := range []struct{ kb, want int64 }{{1048576, 512 << 20}, {524288, 256 << 20}} {
		putMeminfo(t, root, fmt.Sprintf("MemTotal:       %d kB\n", c.kb))
		if n := budget(); n != c.want {
			t.Fatalf("%d MiB holds a run of %d MiB, want %d", c.kb>>10, n>>20, c.want>>20)
		}
	}
}

func putMeminfo(t *testing.T, root, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "proc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "proc", "meminfo"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// hangRSS has every reading of a Claude Code run's memory hang until the
// test ends, as `ps -A` did in the kernel past its kill on a Mac with a
// stale NFS mount, Wait waiting on it for good (mayne_wong on X).
func hangRSS(t *testing.T) {
	t.Helper()
	hang := make(chan struct{})
	old := claudeRunRSS
	claudeRunRSS = func(*proc.Tree) (int64, bool) {
		<-hang
		return 0, false
	}
	wait := readingsOwned(t)
	var once sync.Once
	release := func() { once.Do(func() { close(hang) }) }
	readingsNow.release = append(readingsNow.release, release)
	t.Cleanup(func() {
		release()
		wait()
		claudeRunRSS = old
	})
}

// returnsWithin fails when do hasn't returned in d.
func returnsWithin(t *testing.T, what string, d time.Duration, do func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		do()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s hasn't returned in %s", what, d)
	}
}

// A run's memory is read once its turn is over, and the reading can hang:
// on a Mac with a stale NFS mount `ps -A` sat in the kernel past its kill.
// Read on the request, before its handler returned, it held the request's
// slot (a key's MaxConcurrency, a provider's) for good, one more each
// turn, until every request waited and was refused (mayne_wong on X). A
// reading that never comes holds no request: not a whole turn's, not one
// whose reply calls tools.
func TestHungRSSHoldsNoTurn(t *testing.T) {
	hangRSS(t)
	h := newScriptHarness(t, "ok", "")
	freshRoom(t, 4)
	returnsWithin(t, "a whole turn with its run's memory unread", 20*time.Second, func() { h.ask("rules A", "a1") })
	returnsWithin(t, "the next turn", 20*time.Second, func() { h.ask("rules A", "a1", "a2") })
	if runs := h.runs(); len(runs) != 1 {
		t.Fatalf("a run whose memory couldn't be read wasn't kept: %v", runs)
	}
}

func TestHungRSSHoldsNoParkedTurn(t *testing.T) {
	hangRSS(t)
	fakeClaudeCalling(t)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	var pid int
	returnsWithin(t, "a turn that calls tools with its run's memory unread", 20*time.Second, func() {
		pid = askForCall(t, s, context.Background(), "read a file")
	})
	if pid == 0 || !alive(pid) {
		t.Fatal("a run whose memory couldn't be read wasn't kept waiting on its tool calls")
	}
}
