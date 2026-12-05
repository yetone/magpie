//go:build windows

package library

import "golang.org/x/sys/windows"

// errDiskFull is what a write the disk has no room for fails with.
var errDiskFull error = windows.ERROR_DISK_FULL
