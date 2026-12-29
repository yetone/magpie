package dirent

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files, and
// wait for the system's word as long as a busy machine takes to give it.
func TestMain(m *testing.M) {
	probeWait, trustFor = 30*time.Second, time.Minute
	testenv.Main(m)
}
