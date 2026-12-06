package tuitools

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// helperEnv makes the test binary the helper itself, as an agent starts
// it: a process of its own, reading the environment it was handed.
const helperEnv = "TUITOOLS_TEST_HELPER"

// helperArgsEnv, when set, are the helper's arguments, a line each, as
// a tool server's configuration names them.
const helperArgsEnv = "TUITOOLS_TEST_HELPER_ARGS"

// The tests run in a home of their own, never the user's real files.
func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) != "" {
		var args []string
		if a := os.Getenv(helperArgsEnv); a != "" {
			args = strings.Split(a, "\n")
		}
		if err := RunMCP(args); err != nil {
			os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
	testenv.Main(m)
}
