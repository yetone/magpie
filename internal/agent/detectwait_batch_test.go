package agent

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// batchAgents is n agents that answer at once, and one, first, whose look
// is h's.
func batchAgents(t *testing.T, n int, h *hungLook) []*Agent {
	dir := t.TempDir()
	all := []*Agent{{ID: "magpie-test-hung", Dir: filepath.Join(dir, "hung"), detect: h.look}}
	for i := range n {
		all = append(all, &Agent{ID: fmt.Sprintf("magpie-test-%d", i), Dir: filepath.Join(dir, fmt.Sprint(i)), detect: func() bool { return true }})
	}
	return all
}

// A pass over the agents looks at them on one goroutine: a window's
// state poll made a goroutine, a timer and a sleep and wake-up for each
// of ~150 agents, ~10% of its CPU.
func TestDetectedInLooksOnOneGoroutine(t *testing.T) {
	h := newHungLook(t)
	all := batchAgents(t, 40, h)
	before := lookGoroutines.Load()
	if got := DetectedIn(all); len(got) != len(all) {
		t.Fatalf("%d of %d agents found", len(got), len(all))
	}
	if n := lookGoroutines.Load() - before; n != 1 {
		t.Fatalf("%d goroutines for %d looks, want 1", n, len(all))
	}
}

// One look that hangs holds up none of the others in its pass (#8245):
// after lookStall another goroutine takes the looks after it, and each
// answers. The hung one is unknown, found by no look yet.
func TestHungLookHoldsUpNoOtherInAPass(t *testing.T) {
	h := newHungLook(t)
	h.hang.Store(true)
	was := lookStall
	lookStall = 10 * time.Millisecond
	defer func() { lookStall = was }()
	all := batchAgents(t, 5, h)
	got := DetectedIn(all)
	if len(got) != 5 || got[0] == all[0] {
		var ids []string
		for _, a := range got {
			ids = append(ids, a.ID)
		}
		t.Fatalf("found %v, want the 5 that answer and not the hung one", ids)
	}
}

// At the deadline every look its pass hasn't begun gets a goroutine of
// its own, so none stays out unmade: one out is never started again, and
// would answer nothing for good.
func TestLookAllLeavesNoLookUnmade(t *testing.T) {
	h := newHungLook(t)
	h.hang.Store(true)
	was := lookStall
	lookStall = time.Hour
	defer func() { lookStall = was }()
	waitFor(100 * time.Millisecond)
	DetectedIn(batchAgents(t, 5, h))
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		detects.Lock()
		n := len(detects.out)
		detects.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d looks out, want the hung one alone", n)
		}
	}
	if n := h.starts.Load(); n != 1 {
		t.Fatalf("the hung look started %d times", n)
	}
}

// A look that asks for another agent's answer in its own pass waits on
// no one: that look, not begun yet, is made at once on a goroutine of its
// own, rather than after the look waiting on it, which would have given
// up on it at the deadline and answered "no".
func TestALookAskingAnotherInItsPassWaitsOnNoOne(t *testing.T) {
	h := newHungLook(t)
	was := lookStall
	lookStall = time.Hour
	defer func() { lookStall = was }()
	dir := t.TempDir()
	y := &Agent{ID: "magpie-test-y", Dir: filepath.Join(dir, "y"), detect: h.look}
	x := &Agent{ID: "magpie-test-x", Dir: filepath.Join(dir, "x"), detect: func() bool { return y.Detected() }}
	for _, held := range []bool{false, true} {
		if held {
			release := provider.Hold()
			defer release()
		}
		if got := DetectedIn([]*Agent{x, y}); len(got) != 2 {
			t.Fatalf("held %v: %d of 2 found", held, len(got))
		}
	}
}
