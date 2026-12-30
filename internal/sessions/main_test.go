package sessions

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

var testZone atomic.Pointer[time.Location]

// The tests run in a home of their own, never the user's real files, and
// a scan's buffer given back is filled with garbage, so a reader that kept
// a line past its scan fails here rather than for a user.
func TestMain(m *testing.M) {
	testZone.Store(time.Local)
	systemZone = testZone.Load
	poisonReleased = true
	// a test's saves are written as they come; save_gap_test.go sets the
	// gaps
	saveGap, pollSaveGap = 0, 0
	revRest = 0 // nor do windows wait (revisions_rest_test.go sets it)
	testenv.Main(m)
}
