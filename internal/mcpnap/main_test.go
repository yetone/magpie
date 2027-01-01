package mcpnap

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) {
	if log := os.Getenv(childLog); log != "" && child != nil {
		os.Exit(child(log))
	}
	testenv.Main(m)
}

const childLog = "MAGPIE_NAP_TEST_LOG"

// child is the server a test runs as its own process, where one can nap.
var child func(log string) int
