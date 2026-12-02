package gateway

import (
	"context"
	"testing"
)

// A loaded full-suite run can keep the usage read from coming back within
// a fixed deadline (#7912), so the near-cap tests wait on the reading
// itself: the context they hand it ends with the test, not on a timer.
func TestNearCapUsageWaitsPastTheOldTimeout(t *testing.T) {
	was := readUsageNow
	t.Cleanup(func() { readUsageNow = was })
	asked := false
	readUsageNow = func(ctx context.Context, _ string, _ ...string) bool {
		asked = true
		if at, ok := ctx.Deadline(); ok {
			t.Errorf("the read has a deadline of its own (%v): a busy run can pass it", at)
		}
		return true
	}
	readNearCapUsage(t, "me@example.com")
	if !asked {
		t.Fatal("the usage was never read")
	}
}
