package cli

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// An MCP server an agent starts (magpie mcp <name>) runs on one P,
// whatever the machine's cores: it relays lines to the gateway, and
// each agent session starts five or more of them.
func TestMCPServersRunOnOneP(t *testing.T) {
	if name := os.Getenv("CLI_MCP_ONEP_CHILD"); name != "" {
		// an argument none of them takes: each says so and ends, before
		// it reads stdin or asks the gateway anything
		err := run([]string{"mcp", name, "extra"})
		fmt.Printf("ONEP %d %v\n", runtime.GOMAXPROCS(0), err != nil)
		os.Exit(0)
	}
	if runtime.NumCPU() < 2 {
		t.Skip("one CPU: GOMAXPROCS is 1 anyway")
	}
	for _, name := range []string{"memory", "browser", "sessions", "search"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMCPServersRunOnOneP$")
		cmd.Env = append(os.Environ(), "CLI_MCP_ONEP_CHILD="+name, "GOMAXPROCS=")
		cmd.Stdin = strings.NewReader("")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		var line string
		for l := range strings.Lines(string(out)) {
			if strings.HasPrefix(l, "ONEP ") {
				line = strings.TrimSpace(l)
			}
		}
		if line != "ONEP 1 true" {
			t.Fatalf("magpie mcp %s ran with %q, want GOMAXPROCS 1 (and its usage error); output:\n%s", name, line, out)
		}
	}
}
