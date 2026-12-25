package davsync

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files.
func TestMain(m *testing.M) {
	testenv.NoTestLog() // #8401
	// the agents' records are tested in agents_test.go, which shares them
	agentsSkipped = true
	// and the plugins added by their path in locals_test.go
	localsSkipped = true
	// and the Artifacts pages in pages_test.go
	pagesSkipped = true
	testenv.Main(m)
}
