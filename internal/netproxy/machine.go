package netproxy

import "github.com/yetone/magpie/internal/proc"

// machineRead is how the computer's own proxy is read: System Settings →
// Network → Proxies on macOS, Internet Options on Windows, the desktop's
// on Linux.
var machineRead = system

// machineSystem is the computer's own proxy, as System reads it, except
// in a test binary testenv isolated (proc.Isolated): there the computer
// has none. Its proxy is set outside any home, so on a Mac with one set
// the tests of the plugin host's address and key, the proxy check and
// others went through it and were red there alone (#2562, #5370). A test
// of the read itself calls system, or sets readSystem.
func machineSystem() (Proxy, bool) {
	if proc.Isolated() {
		return Proxy{}, true
	}
	return machineRead()
}
