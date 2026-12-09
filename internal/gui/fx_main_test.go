package gui

import (
	"net"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/testenv"
)

// TestMain keeps the rate off the network: a state read with no rate cached
// asks for one behind it (#541), which would otherwise reach the real
// endpoint and land in whatever test runs next. And the tests run in a
// home of their own, never the user's real files.
func TestMain(m *testing.M) {
	// started by TestGatewayFixQuitsOnlyAMagpie as an older magpie
	if addr := os.Getenv("MAGPIE_TEST_FAKE_GATEWAY"); addr != "" {
		fakeOlderGateway(addr)
		return
	}
	// started by TestWebBackendKeepsMemory as a headless magpie web
	if os.Getenv(webMemoryEnv) != "" {
		if os.Getenv(testenv.Marker) == "" {
			os.Exit(2)
		}
		os.Exit(webMemoryChild())
	}
	// started by TestStateWriteGrowsNoBufferItsSize before TestMain's setup
	if os.Getenv(stateWriteAllocEnv) != "" {
		os.Exit(stateWriteAllocChild())
	}
	// started by TestProvidersWriteGrowsNoBufferItsSize, the same way
	if os.Getenv(providersWriteAllocEnv) != "" {
		os.Exit(providersWriteAllocChild())
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		addr := l.Addr().String()
		l.Close() // refused at once from here on
		fx.SetRateURL("http://" + addr + "/")
		os.Setenv("MAGPIE_NOTES_FEED", "http://"+addr+"/") // no test asks the site for notes
	}
	testenv.NoTestLog() // #8401
	// a run in a container (CI's Go in Docker) is not a magpie in one: the
	// tests of gateway mode say when they are
	containerKept = func() bool { return false }
	os.Exit(testenv.Run(m))
}
