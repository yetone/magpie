package skydive

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// playsEngine says the test binary was started as the engine.
func playsEngine() bool { return len(os.Args) > 1 && os.Args[1] == EngineCommand }

func TestMain(m *testing.M) {
	if playsEngine() {
		os.Exit(Main())
	}
	if len(os.Args) > 1 && os.Args[1] == "own" {
		os.Exit(Own())
	}
	testenv.Main(m)
}
