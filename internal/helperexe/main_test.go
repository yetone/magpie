package helperexe

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run the go command, whose module and build caches are in the
// user's home, so the home stays and only the network is held.
func TestMain(m *testing.M) {
	testenv.Offline()
	os.Exit(m.Run())
}
