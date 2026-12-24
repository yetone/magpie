//go:build (windows || (linux && cgo)) && (amd64 || arm64)

package levelzero

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }
