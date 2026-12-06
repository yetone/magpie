package autostart

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files, and
// never ask the system about the user's own login item.
//
// The tests run as the app does, so a `-tags nogui` run checks the same
// records; the ones about a build with no GUI say so themselves.
func TestMain(m *testing.M) {
	keepToTheSandbox()
	guiBuild = true
	testenv.Main(m)
}
