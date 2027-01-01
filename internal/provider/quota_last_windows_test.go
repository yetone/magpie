//go:build windows

package provider

import (
	"syscall"
	"testing"
)

// windowsLost is what Windows says, not a copy someone typed: a Windows or
// Go update that words one another way turns this red, not a user's
// quota card.
func TestWindowsLostIsWindowsWords(t *testing.T) {
	for n, want := range windowsLost {
		if got := syscall.Errno(n).Error(); got != want {
			t.Errorf("errno %d says %q, windowsLost has %q", n, got, want)
		}
	}
}
