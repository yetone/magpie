//go:build !windows

package library

import (
	"errors"
	"syscall"
)

// noSpace is whether err is a write the disk had no room for, or one over
// the user's quota there.
func noSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
