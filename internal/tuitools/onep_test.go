package tuitools

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// The tool server runs on one P, whatever the machine's cores: it answers
// one agent's tool calls, each waiting on magpie, and on a P a core its
// idle Ps kept threads of their own.
func TestMCPServerRunsOnOneP(t *testing.T) {
	if os.Getenv("TUITOOLS_ONEP_CHILD") != "" {
		// no callback or tools named: RunMCP says how it is used and ends
		err := RunMCP(nil)
		fmt.Printf("ONEP %d %v\n", runtime.GOMAXPROCS(0), err != nil)
		os.Exit(0)
	}
	if runtime.NumCPU() < 2 {
		t.Skip("one CPU: GOMAXPROCS is 1 anyway")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPServerRunsOnOneP$")
	cmd.Env = append(os.Environ(), "TUITOOLS_ONEP_CHILD=1", "GOMAXPROCS=", "MAGPIE_MCP_CALLBACK=")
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
		t.Fatalf("the server ran with %q, want GOMAXPROCS 1 (and RunMCP's usage error); output:\n%s", line, out)
	}
}
