package claudetui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// The helper runs on one P, whatever the machine's cores: it relays one
// Claude Code's terminal and files and has nothing to run in parallel,
// and on a P a core each read woke idle Ps' threads (twice the CPU
// behind a redraw).
func TestHelperRunsOnOneP(t *testing.T) {
	if os.Getenv("CLAUDETUI_ONEP_CHILD") != "" {
		// no Claude Code named: Run says how it is used and ends
		err := Run(nil)
		fmt.Printf("ONEP %d %v\n", runtime.GOMAXPROCS(0), err != nil)
		os.Exit(0)
	}
	if runtime.NumCPU() < 2 {
		t.Skip("one CPU: GOMAXPROCS is 1 anyway")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperRunsOnOneP$")
	cmd.Env = append(os.Environ(), "CLAUDETUI_ONEP_CHILD=1", "GOMAXPROCS=")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var line string
	for l := range strings.Lines(string(out)) {
		if strings.HasPrefix(l, "ONEP ") {
			line = strings.TrimSpace(l)
		}
	}
	if line != "ONEP 1 true" {
		t.Fatalf("the helper ran with %q, want GOMAXPROCS 1 (and Run's usage error); output:\n%s", line, out)
	}
}
