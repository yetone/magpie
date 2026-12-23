package gui

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/fx"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// TestMain keeps the rate off the network: a state read with no rate cached
// asks for one behind it (#541), which would otherwise reach the real
// endpoint and land in whatever test runs next. The tests run in a home of
// their own, never the user's real files, and off the network
// (testenv.Offline): an account a test signs in has its Codex models
// asked for behind the save, which went to chatgpt.com with the
// fixture's token (TestAccountSaveKeepsPriceRate, #5255).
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
	if os.Getenv(presetsWriteAllocEnv) != "" {
		os.Exit(presetsWriteAllocChild())
	}
	if os.Getenv(providersWriteAllocEnv) != "" {
		os.Exit(providersWriteAllocChild())
	}
	// started by TestProvidersWriteCopiesNoRow, the same way
	if os.Getenv(rowsWriteAllocEnv) != "" {
		os.Exit(rowsWriteAllocChild())
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		addr := l.Addr().String()
		l.Close() // refused at once from here on
		fx.SetRateURL("http://" + addr + "/")
		os.Setenv("MAGPIE_NOTES_FEED", "http://"+addr+"/") // no test asks the site for notes
	}
	testenv.NoTestLog()           // #8401
	testenv.ZoneQuiet = fx.Settle // a stale rate is asked for behind a read
	// a run in a container (CI's Go in Docker) is not a magpie in one: the
	// tests of gateway mode say when they are
	containerKept = func() bool { return false }
	// nor is Claude Code downloaded for a Claude account a test adds
	fetchClaudeCode = func() (bool, error) { return false, nil }
	// a test's Codex effort is built from a few files: its first answer
	// waits for it, never going without it on a loaded machine
	effortFirstWait = time.Hour
	os.Exit(testenv.RunIn(m, func(string) { testenv.Offline() }))
}

// A signed-in account's Codex models are refused at once, never asked of
// chatgpt.com (#5255). Offline judges an address without looking it up,
// so the test asks its dialer for a documentation address (TEST-NET-1)
// with a context already ended: with Offline the dial is refused, and
// without it the dial ends before a packet goes out, so the test never
// reaches the network, red or green.
func TestStaysOffTheNetwork(t *testing.T) {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		t.Fatalf("http.DefaultTransport is a %T, not the *http.Transport testenv.Offline guards", http.DefaultTransport)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conn, err := tr.DialContext(ctx, "tcp", "192.0.2.1:443")
	if err == nil {
		conn.Close()
		t.Fatal("dialed 192.0.2.1: the package's tests reach the network")
	}
	if !strings.Contains(err.Error(), "tests stay off the network") {
		t.Fatalf("%v, not testenv's refusal: the package's tests reach the network (%s among them)", err, provider.CodexBase)
	}
}
