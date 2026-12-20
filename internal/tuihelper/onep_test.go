package tuihelper

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// The helper runs on one P, whatever the machine's cores: it relays one
// program's terminal and has nothing to run in parallel, and on a P a
// core each read woke idle Ps' threads (twice the CPU behind a redraw).
func TestHelperRunsOnOneP(t *testing.T) {
	if os.Getenv("TUIHELPER_ONEP_CHILD") != "" {
		// standard input is empty: Run ends at once, at its EOF
		err := Run(nil)
		fmt.Printf("ONEP %d %v\n", runtime.GOMAXPROCS(0), err)
		os.Exit(0)
	}
	if runtime.NumCPU() < 2 {
		t.Skip("one CPU: GOMAXPROCS is 1 anyway")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperRunsOnOneP$")
	cmd.Env = append(os.Environ(), "TUIHELPER_ONEP_CHILD=1", "GOMAXPROCS=")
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
	if line != "ONEP 1 <nil>" {
		t.Fatalf("the helper ran with %q, want GOMAXPROCS 1 and no error; output:\n%s", line, out)
	}
}
