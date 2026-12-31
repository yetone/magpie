package netproxy

import (
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A test binary testenv isolated reads no proxy of the computer's own: a
// Mac with one set in System Settings had the plugin host's tests and the
// proxy check red there alone (#2562, #5370). Outside one, System reads
// the computer's as it did.
func TestIsolatedTestsReadNoMachineProxy(t *testing.T) {
	set := Proxy{URL: "http://127.0.0.1:7979", HTTP: "http://127.0.0.1:7979"}
	asked := 0
	was := machineRead
	machineRead = func() (Proxy, bool) { asked++; return set, true }
	t.Cleanup(func() { machineRead = was })

	if p, ok := readSystem(); !ok || p.URL != "" || asked != 0 {
		t.Fatalf("in an isolated test the system read gave %+v, %v and asked the computer %d times; want no proxy, asked none", p, ok, asked)
	}

	t.Setenv(testenv.Marker, "")
	if p, ok := readSystem(); !ok || p.URL != set.URL || asked != 1 {
		t.Fatalf("outside an isolated test the system read gave %+v, %v and asked the computer %d times; want %s, asked once", p, ok, asked, set.URL)
	}
}
