//go:build !darwin && !windows

package autostart

// keepToTheSandbox: only the Mac's switch is asked of the system
func keepToTheSandbox() {}
