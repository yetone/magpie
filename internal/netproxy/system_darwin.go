//go:build !cgo

package netproxy

// system reads what System Settings → Network → Proxies says, through
// scutil (the same dictionary CFNetwork uses): this build has no cgo to
// ask for it itself (sysproxy_darwin.go).
func system() (Proxy, bool) { return readTool(parseScutil, "scutil", "--proxy") }
