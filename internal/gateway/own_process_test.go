package gateway

import (
	"context"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// inOwnProcess is for a test of what magpie holds, which reads the heap of
// the whole process: beside the package's other tests it counted what they
// had left or were still letting go of too, and went red in a long run with
// nothing wrong (#11867). It runs the test again in a process of its own and
// says true once that is over, for the test to return; in that process it
// says false.
func inOwnProcess(t *testing.T) bool {
	t.Helper()
	const own = "MAGPIE_TEST_OWN_PROCESS"
	if os.Getenv(own) == t.Name() {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	most := 5 * time.Minute
	if end, ok := t.Deadline(); ok {
		most = min(most, time.Until(end)-5*time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), most)
	defer cancel()
	cmd := proc.CommandContext(ctx, exe, "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), own+"="+t.Name())
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("in a process of its own it wasn't over in %s\n%s", most.Round(time.Second), out)
	}
	if err != nil {
		t.Fatalf("in a process of its own: %v\n%s", err, out)
	}
	t.Logf("in a process of its own:\n%s", out)
	return true
}
