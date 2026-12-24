//go:build windows

package library

import (
	"errors"

	"golang.org/x/sys/windows"
)

// noSpace is whether err is a write the disk had no room for, or one over
// the user's quota there.
func noSpace(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}
