package guard

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == OpenCommand {
		os.Exit(OpenMain(os.Args[2:]))
	}
	testenv.Main(m)
}
