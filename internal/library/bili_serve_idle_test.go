package library

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// TestBiliServeWithoutBiliDetectsNothing: KeepLinked runs keepBiliServe
// every 30 s. Where bili isn't installed it detects no agent and reads no
// agent's config: each tick did both, ~1.7 MB, on a live idle magpie.
func TestBiliServeWithoutBiliDetectsNothing(t *testing.T) {
	path, det := biliPath, detected
	t.Cleanup(func() { biliPath, detected = path, det })
	biliPath = func() string { return "" }
	asked := 0
	detected = func() []*agent.Agent { asked++; return nil }
	for range 3 {
		keepBiliServe(context.Background())
	}
	if asked != 0 {
		t.Fatalf("agents detected %d times with no bili installed, want 0", asked)
	}
}
