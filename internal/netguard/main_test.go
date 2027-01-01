// Outside the package: testenv imports it.
package netguard_test

import (
	"testing"

	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) {
	netguard.AllocsPerRun = testenv.AllocsPerRun
	testenv.Main(m)
}
