package provider

import (
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// onSmallStack says whether the test goes on here: false in the process it
// was started in, which runs it alone in another whose stack ends at 16 MB
// and fails with what that one said. A stack that runs out ends its whole
// process and can't be recovered from, so the test of a price that went
// round and round (#8962) would end the package's run with it, and name no
// test.
func onSmallStack(t *testing.T) bool {
	t.Helper()
	const here = "MAGPIE_TEST_SMALL_STACK"
	if os.Getenv(here) == t.Name() {
		debug.SetMaxStack(16 << 20)
		return true
	}
	var run []string
	for _, n := range strings.Split(t.Name(), "/") {
		run = append(run, "^"+regexp.QuoteMeta(n)+"$")
	}
	cmd := proc.Command(os.Args[0], "-test.run="+strings.Join(run, "/"), "-test.count=1", "-test.timeout=5m")
	cmd.Env = append(os.Environ(), here+"="+t.Name())
	out, err := cmd.CombinedOutput()
	if err == nil {
		if !strings.Contains(string(out), "PASS") || strings.Contains(string(out), "no tests to run") {
			t.Fatalf("the test didn't run on a small stack: %s", out)
		}
		return false
	}
	// a stack that ran out: its first lines say so, the rest is each turn
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 40 {
		lines = append(lines[:40], "…")
	}
	t.Fatalf("on a small stack: %v\n%s", err, strings.Join(lines, "\n"))
	return false
}
