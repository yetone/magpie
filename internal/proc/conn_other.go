//go:build !darwin && !linux && !windows

package proc

import (
	"errors"
	"net/netip"
)

func connOwner(netip.AddrPort, netip.AddrPort) (int, error) {
	return 0, errors.ErrUnsupported
}

func parent(int) int { return 0 }
