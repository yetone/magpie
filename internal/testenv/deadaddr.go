package testenv

import (
	"math/rand/v2"
	"net"
	"strconv"
	"testing"
)

// DeadAddr is a loopback address ("127.0.0.1:port") a connect is refused
// at: nothing listens on its port, and no listener asking for a free
// port is handed it.
//
// A port a test listens on and frees isn't dead: the kernel hands it to
// the next listener that asks for a free port, in this process or another
// package's test binary, and a request meant to be refused is answered.
// TestOfflineRestsNobody's provider a, at such a port, got a 421 from
// another test's FakeVendor on ubuntu CI (#8515); TestPluginSOCKSProxy's
// bridge dialled itself (9a852ae9d). So DeadAddr's port is one below
// every system's range of ports handed out for ":0" (Linux 32768–60999,
// macOS and Windows 49152–65535), found free when asked. Holding a port
// with a socket that is bound and never listens doesn't do: macOS drops
// a connect to it, so the caller waits out its timeout instead of being
// refused.
func DeadAddr(t testing.TB) string {
	t.Helper()
	for range 200 {
		a := net.JoinHostPort("127.0.0.1", strconv.Itoa(deadPortLow+rand.IntN(deadPortHigh-deadPortLow)))
		l, err := net.Listen("tcp", a)
		if err != nil {
			continue // someone's own fixed port
		}
		l.Close()
		return a
	}
	t.Fatal("no free loopback port below the systems' ranges for \":0\"")
	return ""
}

// The ports DeadAddr picks from: above the ones services usually take,
// below 32768, where Linux starts handing out ports for ":0".
const deadPortLow, deadPortHigh = 20000, 32000
