package agent

import (
	"path/filepath"
	syncatomic "sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// The window's state, its Providers page and its drift each asked every
// agent whether it is here, and the state asked again in RanBy: while a
// request holds the catalog an agent is looked at once, built again or
// not. Outside one every ask looks, and a write of magpie's own has it
// looked at again in the same hold.
func TestDetectionLookedAtOncePerHold(t *testing.T) {
	var looks syncatomic.Int32
	var here syncatomic.Bool
	here.Store(true)
	dir := filepath.Join(t.TempDir(), "agent")
	agent := func() *Agent {
		return &Agent{ID: "magpie-test-held", Dir: dir, detect: func() bool { looks.Add(1); return here.Load() }}
	}

	agent().Detected()
	agent().Detected()
	if n := looks.Load(); n != 2 {
		t.Fatalf("outside a hold: %d looks for 2 asks, want each ask to look", n)
	}

	release := provider.Hold()
	defer release()
	looks.Store(0)
	for range 4 {
		if !agent().Detected() {
			t.Fatal("not found in a hold")
		}
	}
	if n := looks.Load(); n != 1 {
		t.Errorf("in a hold: %d looks for 4 asks, want 1", n)
	}

	here.Store(false)
	filememo.Forget() // magpie wrote a file
	if agent().Detected() {
		t.Error("after magpie wrote a file, still the answer from before it")
	}
}
